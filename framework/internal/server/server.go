// Package server is the framework's server: what an app is, whether it runs
// inside the desktop app or headless. It calls the app's services by the IDs
// Wails' bindings generator gives their methods, sends events to the pages
// that are open, serves the UI, and keeps out anyone without the token.
//
// There is one per process. The generated main registers the app with
// Register; the desktop shell or `<app> serve` then serves it.
//
//	GET  /desktop/hello        what app this is, and its version: no token
//	GET  /desktop/socket       a page's WebSocket: calls, results, events
//	POST /desktop/files        a file the shell uploads for a page
//	GET  /desktop/files/{id}   a file the app offers, for the shell to save
//	the app's own routes       no token: their callers have their own auth
//	everything else            the UI
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
)

// App is what the generated main knows about the app.
type App struct {
	// Name is the app's name in its mode, such as Harbor Dev.
	Name string
	// Version is the build's version.
	Version string
	// Services returns the app's services: the backend's, then the
	// framework's. It is called once, when the server first starts.
	Services func() []application.Service
	// Routes adds the app's own routes, or is nil.
	Routes func(mux *http.ServeMux)
	// UI is the built frontend, or nil.
	UI fs.FS
	// Files is the folder uploads are kept in.
	Files func() string
}

var (
	appMu sync.Mutex
	app   App
)

// Register records the app. The generated main calls it first.
func Register(a App) {
	appMu.Lock()
	defer appMu.Unlock()
	app = a
}

// Registered is the app Register recorded.
func Registered() App {
	appMu.Lock()
	defer appMu.Unlock()
	return app
}

// TokenCookie is the cookie a page carries the token in.
const TokenCookie = "desktop-token"

// Server is the process's one server.
type Server struct {
	// token is what Serve serves it with; "" for none.
	token   string
	methods *methods
	app     *http.ServeMux
	own     *http.ServeMux
	ui      http.Handler
	stops   []func()

	mu      sync.Mutex
	clients map[string]*conn
}

var (
	currentMu sync.Mutex
	current   *Server
	extra     = map[string]http.Handler{}
	extraMu   sync.Mutex
)

// Handle adds a route of the framework's own, behind the token, such as the
// security key relay. Call it before the server starts: from an init.
func Handle(pattern string, h http.Handler) {
	extraMu.Lock()
	defer extraMu.Unlock()
	extra[pattern] = h
}

// Start makes the server: it calls the app's Services, starts them, and
// builds its routes. Every later call returns the same server, until
// Shutdown stops it; the next Start then makes a new one, as the desktop
// app does when you go back to the server on this computer.
func Start() (*Server, error) {
	currentMu.Lock()
	defer currentMu.Unlock()
	if current != nil {
		return current, nil
	}
	s, err := start(Registered())
	if err != nil {
		return nil, err
	}
	current = s
	return s, nil
}

func start(a App) (*Server, error) {
	s := &Server{methods: newMethods(), clients: map[string]*conn{}}
	var svcs []application.Service
	if a.Services != nil {
		svcs = a.Services()
	}
	for _, svc := range svcs {
		if err := s.methods.add(svc.Instance()); err != nil {
			return nil, err
		}
	}
	// Each service starts in order; one that fails stops those before it.
	for _, svc := range svcs {
		inst := svc.Instance()
		if st, ok := inst.(application.ServiceStartup); ok {
			if err := st.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
				s.shutdown()
				return nil, fmt.Errorf("%T did not start: %w", inst, err)
			}
		}
		if sd, ok := inst.(application.ServiceShutdown); ok {
			s.stops = append(s.stops, func() {
				if err := sd.ServiceShutdown(); err != nil {
					log.Printf("desktop: %T did not shut down: %v", inst, err)
				}
			})
		}
	}

	s.app = http.NewServeMux()
	if a.Routes != nil {
		a.Routes(s.app)
	}
	s.own = http.NewServeMux()
	s.own.HandleFunc("GET /desktop/socket", s.socket)
	s.own.HandleFunc("POST /desktop/files", s.upload(a.Files))
	s.own.HandleFunc("GET /desktop/files/{id}", s.download)
	extraMu.Lock()
	for p, h := range extra {
		s.own.Handle(p, h)
	}
	extraMu.Unlock()
	switch vite := strings.TrimSpace(os.Getenv(appstate.EnvVite)); {
	case vite != "":
		u, err := url.Parse(vite)
		if err != nil {
			return nil, err
		}
		s.ui = httputil.NewSingleHostReverseProxy(u)
	case a.UI != nil:
		s.ui = spa(a.UI)
	default:
		s.ui = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "this server has no UI", http.StatusNotFound)
		})
	}
	s.own.Handle("/", s.ui)
	return s, nil
}

// shutdown stops the services, last started first.
func (s *Server) shutdown() {
	for i := len(s.stops) - 1; i >= 0; i-- {
		s.stops[i]()
	}
	s.stops = nil
}

// Shutdown stops the services of the server, if it started, and forgets
// it.
func Shutdown() {
	currentMu.Lock()
	defer currentMu.Unlock()
	if current != nil {
		current.closeClients()
		current.shutdown()
		current = nil
	}
}

// Handler serves everything. With a token, every request but the app's own
// routes and hello needs it, and a request whose Host is a name other than
// localhost is refused, so a web page can't reach the server through DNS
// rebinding. With none, the server is open to whoever reaches it.
var Drain func()
var Idle func() bool

func (s *Server) Handler(token string) http.Handler {
	s.mu.Lock()
	s.token = token
	s.mu.Unlock()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desktop/hello" {
			hello(w)
			return
		}
		if _, pattern := s.app.Handler(r); pattern != "" {
			s.app.ServeHTTP(w, r)
			return
		}
		if token != "" {
			if !localHost(r.Host) {
				http.Error(w, "this server answers only at localhost", http.StatusForbidden)
				return
			}
			if q := r.URL.Query().Get("token"); q != "" && r.Method == http.MethodGet && same(q, token) {
				// Lax, not Strict: WebKitGTK does not send a Strict cookie
				// on the redirect that follows, so on Linux the page never
				// got in. Another site's requests for a page's parts, and
				// its sockets, still go without it.
				http.SetCookie(w, &http.Cookie{Name: TokenCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
				v := r.URL.Query()
				v.Del("token")
				u := *r.URL
				u.RawQuery = v.Encode()
				http.Redirect(w, r, u.RequestURI(), http.StatusSeeOther)
				return
			}
			if !authorized(r, token) {
				http.Error(w, "this server needs its token", http.StatusUnauthorized)
				return
			}
		}
		switch r.URL.Path {
		case "/desktop/ready":
			if r.URL.Query().Get("version") != appstate.Version {
				http.Error(w, "wrong version", http.StatusConflict)
			}
			return
		case "/desktop/drain":
			if r.Method != http.MethodPost || token == "" || r.Header.Get("Authorization") == "" {
				http.Error(w, "launcher only", http.StatusForbidden)
				return
			}
			if Drain != nil {
				Drain()
			}
			return
		case "/desktop/idle":
			if Idle != nil && !Idle() {
				http.Error(w, "busy", http.StatusConflict)
			}
			return
		}
		s.own.ServeHTTP(w, r)
	})
}

// Authorized is whether a request to one of the app's own routes may do
// what the server's UI may: the server has no token, as a headless one on
// a tailnet has none, or the request carries it, from a page's cookie or
// as Authorization: Bearer. An app's route that acts for the person whose
// server it is, rather than with auth of its own, checks it.
func Authorized(r *http.Request) bool {
	s := running()
	if s == nil {
		return false
	}
	s.mu.Lock()
	token := s.token
	s.mu.Unlock()
	if token == "" {
		return true
	}
	return localHost(r.Host) && authorized(r, token)
}

func authorized(r *http.Request, token string) bool {
	if c, err := r.Cookie(TokenCookie); err == nil && same(c.Value, token) {
		return true
	}
	if b, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && same(b, token) {
		return true
	}
	return false
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// localHost is whether host, with or without a port, is localhost or an IP
// address: what a page reached through DNS rebinding never has.
func localHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	return h == "localhost" || net.ParseIP(h) != nil
}

// Hello is what GET /desktop/hello answers: which app a server is, so the
// shell can tell a server that is down from one that is something else.
type Hello struct {
	App     string `json:"app"`
	Project string `json:"project"`
	Version string `json:"version"`
}

func hello(w http.ResponseWriter) {
	a := Registered()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(Hello{App: a.Name, Project: appstate.Project, Version: a.Version})
}

// NewToken is a new random token.
func NewToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Serve serves the app on each listener until ctx ends, then stops its
// services. token is as for Handler.
func Serve(ctx context.Context, token string, listeners ...net.Listener) error {
	if file := os.Getenv("DESKTOP_TOKEN_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if len(b) == 0 {
			return errors.New("empty server token")
		}
		token = string(b)
	}
	s, err := Start()
	if err != nil {
		return err
	}
	if len(listeners) == 0 {
		return errors.New("nothing to serve on")
	}
	srv := &http.Server{Handler: s.Handler(token), ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, len(listeners))
	for _, ln := range listeners {
		go func() { errs <- srv.Serve(ln) }()
	}
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
	Shutdown()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// spa serves the built UI: a file if there is one, and index.html for any
// other page, which the UI routes itself.
func spa(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(ui, p); err != nil {
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		if p == "index.html" || path.Ext(p) == "" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
