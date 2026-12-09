package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type Greeter struct{ started, stopped bool }

func (g *Greeter) Greet(name string) string       { return "Hello, " + name }
func (g *Greeter) Fail() (int, error)             { return 0, errors.New("it failed") }
func (g *Greeter) Pair() (int, string)            { return 1, "two" }
func (g *Greeter) Who(ctx context.Context) string { return Client(ctx) }
func (g *Greeter) Wait(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
func (g *Greeter) ServiceStartup(context.Context, application.ServiceOptions) error {
	g.started = true
	return nil
}
func (g *Greeter) ServiceShutdown() error { g.stopped = true; return nil }

// newTest starts a server for the test, as Start would, with token.
func newTest(t *testing.T, token string) (*Server, *httptest.Server, *Greeter) {
	t.Helper()
	g := &Greeter{}
	s, err := start(App{
		Name:     "Test",
		Services: func() []application.Service { return []application.Service{application.NewService(g)} },
		Routes: func(mux *http.ServeMux) {
			mux.HandleFunc("GET /own", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "own") })
		},
		UI:    fstest.MapFS{"index.html": {Data: []byte("<p>ui</p>")}, "app.js": {Data: []byte("js")}},
		Files: func() string { return t.TempDir() },
	})
	if err != nil {
		t.Fatal(err)
	}
	current = s
	hs := httptest.NewServer(s.Handler(token))
	t.Cleanup(func() {
		hs.Close()
		s.shutdown()
		current = nil
	})
	return s, hs, g
}

type page struct {
	t  *testing.T
	ws *websocket.Conn
}

func open(t *testing.T, hs *httptest.Server, client string, header http.Header) *page {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/desktop/socket", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	p := &page{t, ws}
	p.send(map[string]any{"t": "hello", "client": client})
	return p
}

func (p *page) send(v any) {
	b, _ := json.Marshal(v)
	if err := p.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		p.t.Fatal(err)
	}
}

func (p *page) read() map[string]any {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := p.ws.Read(ctx)
	if err != nil {
		p.t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

const pkg = "github.com/michaelckearney/monorepo/framework/internal/server.Greeter."

func TestCalls(t *testing.T) {
	_, hs, g := newTest(t, "")
	if !g.started {
		t.Error("the service did not start")
	}
	p := open(t, hs, "c1", nil)
	cases := []struct {
		msg  map[string]any
		want string
	}{
		{map[string]any{"t": "call", "call": "1", "id": ID(pkg + "Greet"), "args": []any{"Ada"}}, `"value":"Hello, Ada"`},
		{map[string]any{"t": "call", "call": "2", "name": pkg + "Greet", "args": []any{"Bo"}}, `"value":"Hello, Bo"`},
		{map[string]any{"t": "call", "call": "3", "name": pkg + "Fail"}, `"cause":{},"error":"it failed","kind":"RuntimeError"`},
		{map[string]any{"t": "call", "call": "4", "name": pkg + "Pair"}, `"value":[1,"two"]`},
		{map[string]any{"t": "call", "call": "5", "name": pkg + "Who"}, `"value":"c1"`},
		{map[string]any{"t": "call", "call": "6", "name": pkg + "Greet", "args": []any{1}}, `argument 1`},
		{map[string]any{"t": "call", "call": "7", "name": pkg + "ServiceShutdown"}, `there is no method`},
	}
	for _, c := range cases {
		p.send(c.msg)
		b, _ := json.Marshal(p.read())
		if !strings.Contains(string(b), c.want) {
			t.Errorf("%v: got %s, want %s", c.msg["call"], b, c.want)
		}
	}
	// A call cancelled while it runs ends with its context's error.
	p.send(map[string]any{"t": "call", "call": "8", "name": pkg + "Wait"})
	p.send(map[string]any{"t": "cancel", "call": "8"})
	if m := p.read(); m["error"] != "context canceled" {
		t.Errorf("a cancelled call: %v", m)
	}
}

func TestEvents(t *testing.T) {
	s, hs, _ := newTest(t, "")
	a := open(t, hs, "a", nil)
	b := open(t, hs, "b", nil)
	waitClients(t, s, 2)
	EmitTo("a", "mine", 1)
	Emit("all", 2)
	if m := a.read(); m["name"] != "mine" {
		t.Errorf("a got %v first", m)
	}
	if m := a.read(); m["name"] != "all" {
		t.Errorf("a got %v second", m)
	}
	if m := b.read(); m["name"] != "all" {
		t.Errorf("b got %v, not only the event to all", m)
	}
}

func waitClients(t *testing.T, s *Server, n int) {
	for range 100 {
		s.mu.Lock()
		got := len(s.clients)
		s.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("not %d clients", n)
}

func TestLatestReplaces(t *testing.T) {
	c := &conn{wake: make(chan struct{}, 1)}
	c.send("frame:1", []byte("old"))
	c.send("", []byte("other"))
	c.send("frame:1", []byte("new"))
	if len(c.queue) != 2 || string(c.queue[0].msg) != "new" || string(c.queue[1].msg) != "other" {
		t.Errorf("queue: %q", c.queue)
	}
}

func TestToken(t *testing.T) {
	_, hs, _ := newTest(t, "secret")
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, h http.Header) *http.Response {
		req, _ := http.NewRequest("GET", hs.URL+path, nil)
		for k, v := range h {
			req.Header[k] = v
		}
		resp, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := get("/", nil); r.StatusCode != 401 {
		t.Errorf("no token: %d", r.StatusCode)
	}
	if r := get("/own", nil); r.StatusCode != 200 {
		t.Errorf("the app's own route: %d", r.StatusCode)
	}
	if r := get("/desktop/hello", nil); r.StatusCode != 200 {
		t.Errorf("hello: %d", r.StatusCode)
	}
	r := get("/?token=secret", nil)
	if r.StatusCode != 303 || r.Header.Get("Location") != "/" {
		t.Fatalf("the token in the URL: %d to %q", r.StatusCode, r.Header.Get("Location"))
	}
	cookie := r.Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("the cookie: %+v", cookie)
	}
	if r := get("/", http.Header{"Cookie": {cookie.String()}}); r.StatusCode != 200 {
		t.Errorf("with the cookie: %d", r.StatusCode)
	}
	if r := get("/app.js", http.Header{"Authorization": {"Bearer secret"}}); r.StatusCode != 200 {
		t.Errorf("with the bearer token: %d", r.StatusCode)
	}
	if r := get("/", http.Header{"Authorization": {"Bearer wrong"}}); r.StatusCode != 401 {
		t.Errorf("with the wrong token: %d", r.StatusCode)
	}
	req, _ := http.NewRequest("GET", hs.URL+"/", nil)
	req.Host = "evil.example:80"
	req.Header.Set("Authorization", "Bearer secret")
	if r, _ := noRedirect.Do(req); r == nil || r.StatusCode != 403 {
		t.Errorf("a name other than localhost was let in")
	}
}

func TestUploadAndOffer(t *testing.T) {
	_, hs, _ := newTest(t, "")
	resp, err := http.Post(hs.URL+"/desktop/files?name=notes.txt", "application/octet-stream", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	var f File
	json.NewDecoder(resp.Body).Decode(&f)
	resp.Body.Close()
	got, err := Lookup(f.ID)
	if err != nil || got.Name != "notes.txt" || got.Size != 5 {
		t.Fatalf("upload: %+v %v", got, err)
	}
	resp, err = http.Get(hs.URL + "/desktop/files/" + f.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "hello" {
		t.Errorf("download: %q", b)
	}
}

func TestUI(t *testing.T) {
	_, hs, _ := newTest(t, "")
	for path, want := range map[string]string{"/": "<p>ui</p>", "/somewhere": "<p>ui</p>", "/app.js": "js"} {
		resp, err := http.Get(hs.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != want {
			t.Errorf("%s: %q", path, b)
		}
	}
	if resp, _ := http.Get(hs.URL + "/missing.js"); resp.StatusCode != 404 {
		t.Errorf("a missing file: %d", resp.StatusCode)
	}
}

// The desktop app stops the server on this computer when you switch to
// another, and starts it again when you come back: each start is a new
// server, with its services started again.
func TestStartAfterShutdown(t *testing.T) {
	var made []*Greeter
	Register(App{Name: "Test", Services: func() []application.Service {
		g := &Greeter{}
		made = append(made, g)
		return []application.Service{application.NewService(g)}
	}})
	t.Cleanup(func() { Register(App{}) })
	first, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := Start(); again != first {
		t.Fatal("a second Start made another server while the first runs")
	}
	Shutdown()
	if len(made) != 1 || !made[0].stopped {
		t.Fatalf("Shutdown did not stop the services: %+v", made)
	}
	second, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Shutdown)
	if second == first || len(made) != 2 || !made[1].started {
		t.Fatalf("Start after Shutdown: same server %v, services %+v", second == first, made)
	}
}
