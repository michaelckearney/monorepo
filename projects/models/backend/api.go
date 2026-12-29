package backend

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

type API struct {
	Port     int    `json:"port"`
	Network  bool   `json:"network"`
	Token    string `json:"token"`
	Endpoint string `json:"endpoint"`
}

type apiServer struct {
	*http.Server
	active atomic.Int64
}

func (c *Control) startAPI() {
	a := API{Port: 8000}
	if data, err := os.ReadFile(filepath.Join(desktop.DataDir(), "models.yaml")); err == nil {
		var h host
		if json.Unmarshal(data, &h) == nil && h.validate() == nil {
			a.Port, _ = strconv.Atoi(h.Port)
		}
	}
	if desktop.Mode() == "dev" {
		a.Port = 0
	}
	if err := c.db.QueryRow("SELECT port,network,token FROM api WHERE id=1").Scan(&a.Port, &a.Network, &a.Token); err != nil && err != sql.ErrNoRows {
		panic(err)
	}
	c.api = a
	if err := c.bind(a); err != nil {
		c.problem = err.Error()
	}
}
func (c *Control) API(ctx context.Context) API {
	desktop.Watch(ctx, "nodes")
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.api
}
func (c *Control) SetAPI(port int, network, rotate bool) error {
	if port < 1024 || port > 65535 || port == 7430 || port == 7431 {
		return errors.New("Choose a port from 1024 to 65535 other than 7430 or 7431")
	}
	c.changes.Lock()
	defer c.changes.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.api
	a.Network = network
	a.Port = port
	if rotate || network && a.Token == "" {
		a.Token = randomID()
	}
	if err := c.bind(a); err != nil {
		return err
	}
	desktop.Changed("nodes")
	return nil
}

func (c *Control) bind(a API) error {
	address := "127.0.0.1"
	if a.Network {
		address = "0.0.0.0"
	}
	current := c.server
	var ln net.Listener
	var err error
	if current == nil || a.Port != c.api.Port || a.Network != c.api.Network {
		if current != nil && a.Port == c.api.Port {
			if current.active.Load() > 0 {
				return errors.New("Wait for active API requests to finish")
			}
			current.Close()
			c.server = nil
		}
		ln, err = net.Listen("tcp", net.JoinHostPort(address, strconv.Itoa(a.Port)))
		if err != nil {
			if current != nil && c.server == nil {
				if restore := c.bind(c.api); restore != nil {
					c.problem = restore.Error()
				}
			}
			return fmt.Errorf("API port unavailable: %w", err)
		}
		a.Endpoint = "http://" + ln.Addr().String() + "/v1"
		if a.Network {
			a.Endpoint = fmt.Sprintf("http://%s:%d/v1", hostname(), a.Port)
		}
	}
	if a.Port != 0 {
		if _, err = c.db.Exec("INSERT INTO api VALUES(1,?,?,?) ON CONFLICT(id) DO UPDATE SET port=excluded.port,network=excluded.network,token=excluded.token", a.Port, a.Network, a.Token); err != nil {
			if ln != nil {
				ln.Close()
			}
			return err
		}
	}
	c.api = a
	c.problem = ""
	if ln != nil {
		server := &apiServer{}
		server.Server = &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			server.active.Add(1)
			defer server.active.Add(-1)
			c.serveAPI(w, r)
		})}
		c.server = server
		go server.Serve(ln)
		if current != nil {
			go current.Shutdown(context.Background())
		}
	}
	return nil
}
func hostname() string {
	name, err := os.Hostname()
	if err != nil {
		return "localhost"
	}
	return name
}
func (c *Control) serveAPI(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "Browser requests are disabled", 403)
		return
	}
	c.mu.RLock()
	a, draining := c.api, c.draining
	c.mu.RUnlock()
	if a.Network && (a.Token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.Token)) != 1) {
		apiError(w, 401, "A valid API key is required")
		return
	}
	if draining {
		apiError(w, 503, "Server is updating")
		return
	}
	if r.Method == "GET" && r.URL.Path == "/health" {
		w.WriteHeader(200)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/v1/models" {
		c.mu.RLock()
		items := []map[string]string{}
		for _, route := range c.routes {
			n := c.nodes[route.Node]
			if n != nil && n.available(route) {
				items = append(items, map[string]string{"id": route.ID, "object": "model", "owned_by": "models"})
			}
		}
		c.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": items})
		return
	}
	if !inferencePath(r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	id, err := readModel(r)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	c.mu.RLock()
	route := c.routes[id]
	n := c.nodes[route.Node]
	c.mu.RUnlock()
	if n == nil {
		apiError(w, 404, "Unknown or disabled model")
		return
	}
	if !n.available(route) {
		apiError(w, 503, "The selected node or revision is unavailable")
		return
	}
	r.Header.Del("Cookie")
	r.Header.Del("Proxy-Authorization")
	r.Header.Del("Authorization")
	// The agent must check this exact configuration, even if the selection
	// changed while the request was in transit.
	r.Header.Set("X-Models-Configuration", route.Key)
	if n.local != nil {
		n.local.ServeHTTP(w, r)
		return
	}
	n.mu.RLock()
	link := n.link
	n.mu.RUnlock()
	if link.address == "" {
		apiError(w, 503, "Node disconnected")
		return
	}
	target, err := url.Parse(link.address)
	if err != nil {
		apiError(w, 502, "Invalid node address")
		return
	}
	proxy := httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.URL.Path = "/node" + p.In.URL.Path
			p.Out.Header.Set("Authorization", "Bearer "+link.token)
		},
		FlushInterval: -1,
		ErrorHandler:  func(w http.ResponseWriter, r *http.Request, err error) { apiError(w, 502, "Node connection failed") },
	}
	proxy.ServeHTTP(w, r)
}

func (n *node) available(route Route) bool {
	if n.local != nil {
		n.local.mu.Lock()
		defer n.local.mu.Unlock()
		v := n.local.models[route.Key]
		return v != nil && v.Enabled && v.apiName() == route.ID && n.local.cached(v.ID, v.Commit)
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.problem != "" || n.link.address == "" {
		return false
	}
	for _, v := range n.state.Models {
		if v.Key == route.Key && v.Enabled && v.apiName() == route.ID {
			for _, s := range n.state.Revisions {
				if s.ID == v.ID && s.Commit == v.Commit {
					return s.Complete
				}
			}
		}
	}
	return false
}
