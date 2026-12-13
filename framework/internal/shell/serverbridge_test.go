package shell

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// bridgeShell is a shell with no window: it records what it would ask you,
// and the servers it would show.
type bridgeShell struct {
	*shell
	answer    bool
	asked     []string
	displayed []Server
	refreshed int
}

func newBridgeShell(t *testing.T) *bridgeShell {
	b := &bridgeShell{answer: true}
	b.shell = &shell{o: Options{Name: "Harbor", Title: "Harbor"}, servers: loadServers(t.TempDir())}
	b.shown = thisComputer
	b.confirm = func(title, message, yes, no string) bool {
		b.asked = append(b.asked, title+" "+message)
		return b.answer
	}
	b.display = func(sv Server) {
		b.displayed = append(b.displayed, sv)
		b.mu.Lock()
		b.shown = sv
		b.mu.Unlock()
	}
	b.refresh = func() { b.refreshed++ }
	return b
}

func (b *bridgeShell) call(t *testing.T, own bool, cap string, args map[string]string) (any, error) {
	t.Helper()
	raw, _ := json.Marshal(args)
	return b.do(own, message{Cap: cap, Args: raw})
}

// anApp is a server of an app, as hello sees it.
func anApp(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/desktop/hello" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"app":"Harbor","project":"","version":"1.0.0"}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func list(t *testing.T, b *bridgeShell, own bool) ServerList {
	t.Helper()
	v, err := b.call(t, own, "servers", nil)
	if err != nil {
		t.Fatal(err)
	}
	return v.(ServerList)
}

func TestServerBridgeAsksAServersPage(t *testing.T) {
	b := newBridgeShell(t)
	home := anApp(t)

	if l := list(t, b, false); len(l.Servers) != 1 || l.Servers[0].ID != Local || l.Shown != Local {
		t.Fatalf("a new list: %+v, want This computer, shown", l)
	}

	// You say no: nothing is added.
	b.answer = false
	v, err := b.call(t, false, "addServer", map[string]string{"url": home, "name": "Home server"})
	if err != nil || v != false || len(b.asked) != 1 || len(list(t, b, false).Servers) != 1 {
		t.Fatalf("declined add: %v %v, asked %q, list %+v", v, err, b.asked, list(t, b, false))
	}
	if !strings.Contains(b.asked[0], "Home server") || !strings.Contains(b.asked[0], home) {
		t.Fatalf("the question %q does not name the server and its address", b.asked[0])
	}

	// You say yes: it is added, after This computer, and not shown.
	b.answer = true
	if v, err := b.call(t, false, "addServer", map[string]string{"url": home, "name": "Home server"}); err != nil || v != true {
		t.Fatalf("add: %v %v", v, err)
	}
	l := list(t, b, false)
	if len(l.Servers) != 2 || l.Servers[0].ID != Local || l.Servers[1].Name != "Home server" || l.Shown != Local || len(b.displayed) != 0 {
		t.Fatalf("after adding: %+v, displayed %+v", l, b.displayed)
	}
	id := l.Servers[1].ID

	// Switching asks too, and a no stays.
	b.answer = false
	if v, err := b.call(t, false, "switchServer", map[string]string{"id": id}); err != nil || v != false || len(b.displayed) != 0 || len(b.asked) != 3 {
		t.Fatalf("declined switch: %v %v, displayed %+v, asked %q", v, err, b.displayed, b.asked)
	}
	b.answer = true
	if v, err := b.call(t, false, "switchServer", map[string]string{"id": id}); err != nil || v != true || len(b.displayed) != 1 || b.displayed[0].ID != id {
		t.Fatalf("switch: %v %v, displayed %+v", v, err, b.displayed)
	}
	if b.servers.selected().ID != id || list(t, b, false).Shown != id {
		t.Fatalf("switched, but selected %q", b.servers.selected().ID)
	}

	// The page of the server shown names it when it asks.
	b.call(t, false, "switchServer", map[string]string{"id": Local})
	if last := b.asked[len(b.asked)-1]; !strings.Contains(last, "Home server") || !strings.Contains(last, "This computer") {
		t.Fatalf("the question %q does not name who asks and where to", last)
	}

	// Removing the server shown shows This computer.
	b.display(Server{ID: id, Name: "Home server", URL: home})
	if _, err := b.call(t, false, "removeServer", map[string]string{"id": id}); err != nil {
		t.Fatal(err)
	}
	if l := list(t, b, false); len(l.Servers) != 1 || b.displayed[len(b.displayed)-1].ID != Local {
		t.Fatalf("after removing the server shown: %+v, displayed %+v", l, b.displayed)
	}
	if _, err := b.call(t, false, "removeServer", map[string]string{"id": Local}); err == nil {
		t.Fatal("This computer was removed")
	}
}

func TestServerBridgeTrustsTheShellsOwnPage(t *testing.T) {
	b := newBridgeShell(t)
	home := anApp(t)
	if v, err := b.call(t, true, "addServer", map[string]string{"url": home}); err != nil || v != true {
		t.Fatalf("add: %v %v", v, err)
	}
	l := list(t, b, true)
	if len(l.Servers) != 2 || l.Servers[1].Name != "127" || b.refreshed != 1 {
		t.Fatalf("after adding: %+v, refreshed %d", l, b.refreshed)
	}
	if v, err := b.call(t, true, "switchServer", map[string]string{"id": l.Servers[1].ID}); err != nil || v != true || len(b.displayed) != 1 {
		t.Fatalf("switch: %v %v", v, err)
	}
	if len(b.asked) != 0 {
		t.Fatalf("the shell's own page was asked about: %q", b.asked)
	}
	if _, err := b.call(t, true, "addServer", map[string]string{"url": "not an address"}); err == nil {
		t.Fatal("added what is not an address")
	}
	if _, err := b.call(t, true, "switchServer", map[string]string{"id": "nope"}); err == nil {
		t.Fatal("switched to a server not in the list")
	}
}

func TestWindowTitleNamesTheServer(t *testing.T) {
	if got := windowTitle("Harbor", thisComputer); got != "Harbor" {
		t.Errorf("on This computer: %q", got)
	}
	if got := windowTitle("Harbor", Server{ID: "a", Name: "Home server", URL: "https://home.example"}); got != "Harbor — Home server" {
		t.Errorf("on another: %q", got)
	}
}

func TestServerCallsAreCapabilities(t *testing.T) {
	for _, c := range []string{"servers", "addServer", "removeServer", "switchServer"} {
		found := false
		for _, have := range capabilities {
			found = found || have == c
		}
		if !found {
			t.Errorf("%s is not a capability a server's page has", c)
		}
	}
}
