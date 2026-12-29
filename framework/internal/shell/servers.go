package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/framework/internal/server"
)

// Local is the ID of the server on this computer, which the desktop app
// runs itself.
const Local = "local"

// Server is a server the shell knows.
type Server struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	SSH  *SSH   `json:"ssh,omitempty"`
	Port int    `json:"port,omitempty"`
	// URL is the server's address, such as https://my-host.example. It is
	// empty for the server on this computer.
	URL string `json:"url,omitempty"`
}

// saved is what the shell keeps in its data folder, in servers.json.
type saved struct {
	Servers  []Server `json:"servers"`
	Selected string   `json:"selected"`
}

// servers are the servers the shell knows, and the one selected, kept in
// the shell's data folder. This computer is always the first, and can't be
// removed; it is selected until you pick another.
type servers struct {
	path string

	mu sync.Mutex
	s  saved
}

// thisComputer is the server the desktop app runs itself.
var thisComputer = Server{ID: Local, Name: "This computer"}

func loadServers(dir string) *servers {
	l := &servers{path: filepath.Join(dir, "servers.json")}
	if b, err := os.ReadFile(l.path); err == nil {
		json.Unmarshal(b, &l.s)
	}
	l.s.Servers = append([]Server{thisComputer}, without(l.s.Servers, Local)...)
	if _, ok := l.find(l.s.Selected); !ok {
		l.s.Selected = Local
	}
	return l
}

func (l *servers) find(id string) (Server, bool) {
	for _, s := range l.s.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return Server{}, false
}

func without(list []Server, id string) []Server {
	var out []Server
	for _, s := range list {
		if s.ID != id {
			out = append(out, s)
		}
	}
	return out
}

func (l *servers) save() error {
	b, err := json.MarshalIndent(l.s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	tmp := l.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}

func (l *servers) list() []Server {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Server{}, l.s.Servers...)
}

// selected is the selected server: this computer, until you pick another.
func (l *servers) selected() Server {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s, ok := l.find(l.s.Selected); ok {
		return s
	}
	return thisComputer
}

func (l *servers) get(id string) (Server, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.find(id)
}

func (l *servers) selectID(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.s.Servers {
		if s.ID == id {
			l.s.Selected = id
			return l.save()
		}
	}
	return fmt.Errorf("there is no server %s", id)
}

// add adds a server at an address, and selects it.
func (l *servers) add(s Server) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, o := range l.s.Servers {
		if o.URL == s.URL {
			l.s.Selected = o.ID
			return l.save()
		}
	}
	s.ID = server.NewToken()[:8]
	l.s.Servers = append(l.s.Servers, s)
	l.s.Selected = s.ID
	return l.save()
}

func (l *servers) replace(next Server) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, other := range l.s.Servers {
		if other.ID != next.ID && other.URL == next.URL {
			return fmt.Errorf("This server is already saved")
		}
	}
	for i, old := range l.s.Servers {
		if old.ID != next.ID || old.ID == Local {
			continue
		}
		l.s.Servers[i] = next
		if err := l.save(); err != nil {
			l.s.Servers[i] = old
			return err
		}
		return nil
	}
	return fmt.Errorf("Server was removed")
}

// remove removes a server, other than this computer. If it was selected,
// this computer is.
func (l *servers) remove(id string) error {
	if id == Local {
		return errors.New("this computer is always in the list")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.s.Servers = without(l.s.Servers, id)
	if l.s.Selected == id {
		l.s.Selected = Local
	}
	return l.save()
}

// normalize makes what you typed an address: https:// if it says nothing,
// and no path.
func normalize(address string) (string, error) {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if address == "" {
		return "", errors.New("give the server's address, such as https://my-host.example")
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("%q is not an address, such as https://my-host.example", address)
	}
	return u.Scheme + "://" + u.Host, nil
}

var client = &http.Client{Timeout: 8 * time.Second}

// hello asks the server at address which app it is.
func hello(ctx context.Context, address string) (server.Hello, error) {
	var h server.Hello
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/desktop/hello", nil)
	if err != nil {
		return h, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return h, fmt.Errorf("nothing answers at %s", address)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&h) != nil || h.App == "" {
		return h, fmt.Errorf("%s answered, but not as a server of this app", address)
	}
	return h, nil
}
