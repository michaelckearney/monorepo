// Package shell is the desktop app: a window that shows one server's UI at
// a time, the servers it knows, and the native features a server's page
// asks for through the bridge. It is a Wails app; the server is not.
//
// The window shows the selected server's own page, as the server serves it:
// this computer's, which the shell runs itself, until you pick another. The
// shell's own pages, its settings, and the page for a server it can't
// reach, come from its bundled frontend. Nothing of the shell's is drawn
// over a server's page: an app's Settings has the shared Servers part,
// which asks the shell through the bridge (serverbridge.go), and the
// window's title names the server shown.
package shell

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/framework/browser/securitykey"
	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/feature"
	"github.com/michaelckearney/monorepo/framework/internal/server"
)

// Options are what the generated main knows about the app.
type Options struct {
	Name, ID, Title string
	Width, Height   int
	Icon            []byte
	Settings        string
	Menus           []Submenu
	// UI is the shell's own frontend.
	UI fs.FS
}

// view is what the shell's own page shows.
type view struct {
	// Page is settings, unreachable, or connecting.
	Page string `json:"page"`
	// Server and Error are the server that can't be reached, and why.
	Server *Server `json:"server,omitempty"`
	Error  string  `json:"error,omitempty"`
}

type shell struct {
	o       Options
	app     *application.App
	win     *application.WebviewWindow
	servers *servers
	// dev is set under harness run, and when a harness runs a branch on
	// this computer: the shell runs the server on this computer, under
	// harness run with the UI from Vite, and shows nothing else.
	dev bool

	mu sync.Mutex
	// page is the page in the window, as its hello said: its secret, and
	// whether it is the shell's own or the server's.
	secret   string
	own      bool
	started  bool
	shown    Server
	view     view
	localURL string
	localTok string
	// stopLocal stops the server on this computer, which runs while it is
	// shown.
	stopLocal func()
	update    string
	updateErr string
	// relay stops relaying this computer's security keys to the server
	// shown.
	relay context.CancelFunc

	// confirm asks you a question, display shows a server in the window, and
	// refresh shows the shell's own page its state again: the dialog,
	// show, and the settings page, but for a test.
	confirm func(title, message, yes, no string) bool
	display func(Server)
	refresh func()
}

// Run runs the desktop app until its window closes.
func Run(o Options) {
	if err := displayMissing(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n\nTo run the server alone, with no window: %s serve -addr 127.0.0.1:7400\n", o.Name, err, os.Args[0])
		os.Exit(1)
	}
	s := &shell{o: o, servers: loadServers(desktop.DataDir()), dev: os.Getenv(appstate.EnvVite) != "" || os.Getenv(appstate.EnvRun) != ""}
	s.view = view{Page: "connecting"}
	s.confirm, s.display = s.question, s.show
	s.refresh = func() { s.emit("state", s.state()) }
	s.app = application.New(application.Options{
		Name: o.Name,
		Icon: o.Icon,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(o.UI),
		},
		RawMessageHandler: s.message,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			ApplicationID: o.ID,
		},
	})
	s.app.Menu.SetApplicationMenu(menu(o.Name, o.Settings, o.Menus, s.menuEvent, s.openSettings))
	s.win = s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  o.Title,
		Width:  o.Width,
		Height: o.Height,
		URL:    "/",
	})
	// What the app's features started, such as a branch Harness runs, and
	// the server on this computer stop as the app quits: here, since on
	// macOS quitting ends the process before Run returns.
	s.app.OnShutdown(func() {
		feature.Quit()
		s.stopLocalServer()
	})
	go s.updates()
	err := s.app.Run()
	s.stopLocalServer()
	if err != nil {
		log.Fatal(err)
	}
}

// first shows the selected server, once the window has loaded the shell's
// page and can be navigated.
func (s *shell) first() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	if s.dev {
		s.showLocal()
		return
	}
	s.show(s.servers.selected())
}

// show loads a server's page in the window, or the shell's page for it if
// it can't be reached. Showing another server stops the one on this
// computer; its data stays, for when you come back to it.
func (s *shell) show(sv Server) {
	if sv.ID == Local {
		s.showLocal()
		return
	}
	s.stopLocalServer()
	s.mu.Lock()
	s.shown = sv
	s.mu.Unlock()
	s.win.SetTitle(windowTitle(s.o.Title, sv))
	s.showPage(view{Page: "connecting", Server: &sv})
	go func() {
		h, err := hello(context.Background(), sv.URL)
		if err == nil && h.Project != "" && appstate.Project != "" && h.Project != appstate.Project {
			err = fmt.Errorf("%s is a server of %s, not %s", sv.URL, h.App, s.o.Name)
		}
		s.mu.Lock()
		still := s.shown.ID == sv.ID
		s.mu.Unlock()
		if !still {
			return
		}
		if err != nil {
			s.showPage(view{Page: "unreachable", Server: &sv, Error: err.Error()})
			return
		}
		s.navigate(sv.URL + "/")
		s.relayKeys(sv.URL)
	}()
}

// showLocal starts the server on this computer, once, and shows it.
func (s *shell) showLocal() {
	s.mu.Lock()
	s.shown = thisComputer
	u := s.localURL
	s.mu.Unlock()
	s.win.SetTitle(s.o.Title)
	if u == "" {
		var err error
		if u, err = s.startLocalServer(); err != nil {
			local := thisComputer
			s.showPage(view{Page: "unreachable", Server: &local, Error: "the server on this computer did not start: " + err.Error()})
			return
		}
	}
	s.mu.Lock()
	tok := s.localTok
	s.mu.Unlock()
	s.navigate(u + "/?token=" + tok)
}

// startLocalServer starts the server on this computer, on a free port with
// a new token, and returns its address.
func (s *shell) startLocalServer() (string, error) {
	if _, err := server.Start(); err != nil {
		server.Shutdown()
		return "", err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		server.Shutdown()
		return "", err
	}
	tok := server.NewToken()
	u := "http://" + ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := server.Serve(ctx, tok, ln); err != nil {
			log.Printf("%s: the server on this computer stopped: %v", s.o.Name, err)
		}
	}()
	s.mu.Lock()
	s.localURL, s.localTok = u, tok
	s.stopLocal = func() {
		cancel()
		<-done
	}
	s.mu.Unlock()
	return u, nil
}

// stopLocalServer stops the server on this computer, if it runs, and waits
// for its services to stop.
func (s *shell) stopLocalServer() {
	s.mu.Lock()
	stop := s.stopLocal
	s.stopLocal, s.localURL, s.localTok = nil, "", ""
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// navigate loads a server's page.
func (s *shell) navigate(u string) {
	s.mu.Lock()
	s.secret, s.own = "", false
	if s.relay != nil {
		s.relay()
		s.relay = nil
	}
	s.mu.Unlock()
	s.win.SetURL(u)
}

// relayKeys relays the security keys plugged into this computer to a
// remote server, until another server is shown: its browser, which signs
// in to sites, runs there. The server on this computer opens them itself.
// It relays the keys plugged in when the server is shown.
func (s *shell) relayKeys(base string) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.relay != nil {
		s.relay()
	}
	s.relay = cancel
	s.mu.Unlock()
	if err := securitykey.RelayTo(ctx, base); err != nil && !errors.Is(err, securitykey.ErrNoUSB) {
		log.Printf("%s: relaying security keys to %s: %v", s.o.Name, base, err)
	}
}

// showPage shows one of the shell's own pages: in place, if the shell's page
// is in the window, or by loading it.
func (s *shell) showPage(v view) {
	s.mu.Lock()
	s.view = v
	own := s.own && s.secret != ""
	s.mu.Unlock()
	if own {
		s.emit("state", s.state())
		return
	}
	s.mu.Lock()
	s.secret, s.own = "", false
	if s.relay != nil {
		s.relay()
		s.relay = nil
	}
	s.mu.Unlock()
	s.win.SetURL("/")
}

// state is what the shell's page shows.
type state struct {
	App     string   `json:"app"`
	View    view     `json:"view"`
	Servers []Server `json:"servers"`
	Shown   string   `json:"shown"`
}

func (s *shell) state() state {
	s.mu.Lock()
	defer s.mu.Unlock()
	return state{App: s.o.Name, View: s.view, Servers: s.servers.list(), Shown: s.shown.ID}
}

// emit sends the page in the window an event of the shell's.
func (s *shell) emit(name string, data any) {
	s.win.ExecJS(fmt.Sprintf("window.__desktopShell && window.__desktopShell.event(%s, %s)", jsonString(name), jsonValue(data)))
}

// menuEvent sends a menu item's event to a server's page.
func (s *shell) menuEvent(event string) {
	s.mu.Lock()
	own := s.own
	s.mu.Unlock()
	if !own {
		s.emit("menu", event)
	}
}

func (s *shell) openSettings() {
	s.showPage(view{Page: "settings"})
}

// shellOrigin is whether origin is the shell's own frontend, which Wails
// serves itself.
func shellOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return u.Host == "wails.localhost"
	}
	return u.Scheme == "wails"
}

// originOf is the scheme and host of a URL: Wails reports a page's whole
// URL as its origin on macOS.
func originOf(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}
