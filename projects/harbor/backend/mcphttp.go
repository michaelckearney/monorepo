package backend

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP serves Harbor's MCP server over HTTP, at /mcp on Harbor's own server,
// for agents outside Harbor, such as Claude Code. A request needs the token.
// Each server has its own: Claude Code uses the services of the server it
// is given the address of.
type MCP struct {
	path    string
	handler http.Handler

	mu    sync.Mutex
	token string
}

// mcpFile keeps the token in the data folder, so an agent set up once keeps
// working after Harbor restarts.
const mcpFile = "mcp.json"

// mcpServed is the MCP that /mcp serves: the one Services made last.
var mcpServed struct {
	sync.Mutex
	m *MCP
}

func startMCP(server *mcp.Server) (*MCP, error) {
	m, err := newMCP(server, filepath.Join(desktop.DataDir(), mcpFile))
	if err != nil {
		return nil, err
	}
	mcpServed.Lock()
	mcpServed.m = m
	mcpServed.Unlock()
	return m, nil
}

func newMCP(server *mcp.Server, path string) (*MCP, error) {
	var saved struct {
		Token string `json:"token"`
	}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	m := &MCP{path: path, token: saved.Token}
	if m.token == "" {
		m.token = newMCPToken()
		if err := m.save(); err != nil {
			return nil, err
		}
	}
	m.handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	return m, nil
}

// Routes serves Harbor's MCP server at /mcp. The framework leaves the app's
// own routes outside its token; /mcp has Harbor's.
func Routes(mux *http.ServeMux) {
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		mcpServed.Lock()
		m := mcpServed.m
		mcpServed.Unlock()
		if m == nil {
			http.Error(w, "Harbor's MCP server is not running", http.StatusServiceUnavailable)
			return
		}
		m.ServeHTTP(w, r)
	})
}

// ServeHTTP answers a request to the MCP server that has the token.
func (m *MCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	want := []byte("Bearer " + m.token)
	m.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
		http.Error(w, "Harbor's MCP server needs its token: Authorization: Bearer <token>", http.StatusUnauthorized)
		return
	}
	m.handler.ServeHTTP(w, r)
}

func newMCPToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// save writes the token to the data folder. The caller holds mu, or no
// other goroutine has m yet.
func (m *MCP) save() error {
	data, _ := json.Marshal(struct {
		Token string `json:"token"`
	}{m.token})
	return os.WriteFile(m.path, data, 0o600)
}

// Token is the token an agent outside Harbor connects with, at /mcp on the
// server the page came from.
func (m *MCP) Token() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.token
}

// NewToken replaces the token, so an agent given the old one can no longer
// connect, and returns it.
func (m *MCP) NewToken() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.token
	m.token = newMCPToken()
	if err := m.save(); err != nil {
		m.token = old
		return "", err
	}
	return m.token, nil
}
