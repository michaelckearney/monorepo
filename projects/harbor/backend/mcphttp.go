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

// MCP is Harbor's MCP server over HTTP, mounted on Harbor's own server at
// /mcp, behind its own bearer token, for agents outside Harbor such as
// Claude Code. A request to /mcp needs the token.
type MCP struct {
	server *mcp.Server
	path   string
	err    error

	mu    sync.Mutex
	token string
}

// MCPConnection is how an agent outside Harbor connects. The URL is the
// server's own, so the frontend shows it as the address the page was served
// from, which also works from a remote Harbor.
type MCPConnection struct {
	Token string `json:"token"`
}

// mcpFile keeps the token in the data folder, so an agent set up once keeps
// working after Harbor restarts.
const mcpFile = "mcp.json"

// mcpService is Harbor's MCP server, set by Services and mounted at /mcp by
// Routes.
var mcpService *MCP

// Routes are Harbor's own routes on its server, behind their own auth: the
// MCP server, at /mcp, where agents outside Harbor reach it.
func Routes(mux *http.ServeMux) {
	mux.Handle("/mcp", mcpService.handler())
}

func newMCP(server *mcp.Server) *MCP {
	return loadMCP(server, filepath.Join(desktop.DataDir(), mcpFile))
}

// loadMCP reads the token from the data folder, making and saving one the
// first time, so an agent set up once keeps working after Harbor restarts.
func loadMCP(server *mcp.Server, path string) *MCP {
	m := &MCP{server: server, path: path}
	if data, err := os.ReadFile(path); err == nil {
		var saved struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			m.err = fmt.Errorf("%s: %w", path, err)
			return m
		}
		m.token = saved.Token
	}
	if m.token == "" {
		m.token = newMCPToken()
		if err := m.save(); err != nil {
			m.err = err
		}
	}
	return m
}

// handler serves the MCP server, letting through only a request with the
// token. Harbor's own server answers /mcp without its page token, so this is
// the request's only gate.
func (m *MCP) handler() http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return m.server }, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		want := []byte("Bearer " + m.token)
		m.mu.Unlock()
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "Harbor's MCP server needs its token: Authorization: Bearer <token>", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func newMCPToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// save writes the token to the data folder. The caller holds mu, or no other
// goroutine has m yet.
func (m *MCP) save() error {
	data, _ := json.Marshal(struct {
		Token string `json:"token"`
	}{m.token})
	return os.WriteFile(m.path, data, 0o600)
}

// Connection is how to connect an agent outside Harbor to its MCP server.
func (m *MCP) Connection() (MCPConnection, error) {
	if m.err != nil {
		return MCPConnection{}, m.err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return MCPConnection{Token: m.token}, nil
}

// NewToken replaces the token, so an agent given the old one can no longer
// connect.
func (m *MCP) NewToken() (MCPConnection, error) {
	if m.err != nil {
		return MCPConnection{}, m.err
	}
	m.mu.Lock()
	old := m.token
	m.token = newMCPToken()
	if err := m.save(); err != nil {
		m.token = old
		m.mu.Unlock()
		return MCPConnection{}, err
	}
	m.mu.Unlock()
	return m.Connection()
}
