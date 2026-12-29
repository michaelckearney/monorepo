package backend

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

type NodeSettings struct {
	Name       string `json:"name"`
	Host       string `json:"host"`
	User       string `json:"user"`
	Port       int    `json:"port"`
	Key        string `json:"key"`
	Cache      string `json:"cache"`
	Token      string `json:"token"`
	ClearToken bool   `json:"clearToken"`
	Move       bool   `json:"move"`
	Adopt      bool   `json:"adopt"`
}
type NodeSummary struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Host          string     `json:"host"`
	Version       string     `json:"version"`
	LastSeen      string     `json:"lastSeen"`
	Problem       string     `json:"problem"`
	Running       int        `json:"running"`
	Downloads     int        `json:"downloads"`
	Enabled       int        `json:"enabled"`
	Devices       []Device   `json:"devices"`
	Usage         Usage      `json:"usage"`
	Models        []string   `json:"models"`
	Transfers     []Download `json:"transfers"`
	Installations []Model    `json:"installations"`
}
type Route struct {
	ID        string `json:"id"`
	Node      string `json:"node"`
	Key       string `json:"key"`
	Available bool   `json:"available"`
	Name      string `json:"name"`
}
type Directory struct {
	Recipes  []SavedRecipe `json:"recipes"`
	Nodes    []NodeSummary `json:"nodes"`
	Routes   []Route       `json:"routes"`
	Local    bool          `json:"local"`
	Endpoint string        `json:"endpoint"`
	Problem  string        `json:"problem"`
	Draining bool          `json:"draining"`
}

type Control struct {
	db       *sql.DB
	ctx      context.Context
	cancel   context.CancelFunc
	work     sync.WaitGroup
	mu       sync.RWMutex
	nodes    map[string]*node
	routes   map[string]Route
	api      API
	problem  string
	server   *apiServer
	draining bool
	// Serialize changes to the desired route and node membership. Inference
	// only reads the published route and never waits for a remote operation.
	changes sync.Mutex
}

func installation() desktop.Installation {
	major, _ := strconv.Atoi(strings.Split(desktop.Version(), ".")[0])
	return desktop.Installation{Project: "models", Instance: "node", Port: 7431, Repo: desktop.Releases(), Major: major}
}
func randomID() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func newControl(db *sql.DB) *Control {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Control{db: db, ctx: ctx, cancel: cancel, nodes: map[string]*node{}, routes: map[string]Route{}}
	rows, err := db.Query("SELECT id,name,ssh,fingerprint,last_seen,cache FROM nodes")
	if err != nil {
		panic(err)
	}
	for rows.Next() {
		n := &node{problem: "Connecting…"}
		var s string
		if err := rows.Scan(&n.id, &n.name, &s, &n.fingerprint, &n.lastSeen, &n.state.Cache); err != nil {
			panic(err)
		}
		if s != "" {
			if err := json.Unmarshal([]byte(s), &n.ssh); err != nil {
				panic(err)
			}
		}
		c.nodes[n.id] = n
	}
	if err := rows.Close(); err != nil {
		panic(err)
	}
	rows, err = db.Query("SELECT model,node,configuration FROM routes")
	if err != nil {
		panic(err)
	}
	for rows.Next() {
		var r Route
		if err := rows.Scan(&r.ID, &r.Node, &r.Key); err != nil {
			panic(err)
		}
		c.routes[r.ID] = r
	}
	if err := rows.Close(); err != nil {
		panic(err)
	}
	if desktop.Mode() == "dev" && len(c.nodes) == 0 {
		if _, err := db.Exec("INSERT INTO nodes(id,name) VALUES('local','Simulated GPU')"); err != nil {
			panic(err)
		}
		c.nodes["local"] = &node{id: "local", name: "Simulated GPU"}
	}
	for _, n := range c.nodes {
		if n.id == "local" {
			c.start(n)
			c.reconcile(n)
		}
	}
	for _, n := range c.nodes {
		if n.id != "local" {
			c.start(n)
		}
	}
	c.startAPI()
	return c
}

func (c *Control) start(n *node) {
	if n.id == "local" {
		n.local = newManager(c.db)
		if desktop.Mode() == "dev" {
			n.local.fixture()
		} else {
			n.local.initHost()
		}
		n.update(c.ctx)
		return
	}
	c.work.Add(1)
	ctx, cancel := context.WithCancel(c.ctx)
	n.stop = cancel
	go func() { defer c.work.Done(); n.watch(ctx, c) }()
}

func (c *Control) Directory(ctx context.Context) Directory {
	desktop.Watch(ctx, "nodes", "models", "recipes", "routes")
	c.mu.RLock()
	defer c.mu.RUnlock()
	d := Directory{Local: runtime.GOOS == "linux" && c.nodes["local"] == nil, Endpoint: c.api.Endpoint, Problem: c.problem, Draining: c.draining}
	var err error
	d.Recipes, err = c.savedRecipes()
	if err != nil {
		d.Problem = err.Error()
	}
	for _, r := range c.routes {
		if n := c.nodes[r.Node]; n != nil {
			r.Available = n.available(r)
			r.Name = n.name
		}
		d.Routes = append(d.Routes, r)
	}
	for _, n := range c.nodes {
		n.mu.RLock()
		s := n.state
		item := NodeSummary{ID: n.id, Name: n.name, Host: n.ssh.Host, Problem: n.problem, Version: n.version, LastSeen: n.lastSeen}
		n.mu.RUnlock()
		if n.local != nil {
			n.local.mu.Lock()
			item.Problem = n.local.problem
			s.Models = nil
			for _, v := range n.local.models {
				s.Models = append(s.Models, *v)
			}
			s.History = slices.Clone(n.local.history)
			s.Devices = slices.Clone(n.local.devices)
			s.Revisions = slices.Clone(n.local.snapshots)
			s.Downloads = nil
			for _, v := range n.local.downloads {
				s.Downloads = append(s.Downloads, *v)
			}
			n.local.mu.Unlock()
		}
		item.Devices = s.Devices
		item.Transfers = slices.Clone(s.Downloads)
		item.Installations = slices.Clone(s.Models)
		c.decorate(n.id, item.Installations)
		if len(s.History) > 0 {
			item.Usage = s.History[len(s.History)-1]
		}
		for _, v := range s.Models {
			if v.Status == "Running" {
				item.Running++
			}
			if !slices.Contains(item.Models, v.ID) {
				item.Models = append(item.Models, v.ID)
			}
		}
		for _, v := range s.Revisions {
			if !slices.Contains(item.Models, v.ID) {
				item.Models = append(item.Models, v.ID)
			}
		}
		for _, v := range s.Downloads {
			if v.Problem == "" {
				item.Downloads++
			}
			if !slices.Contains(item.Models, v.ID) {
				item.Models = append(item.Models, v.ID)
			}
		}
		for _, r := range d.Routes {
			if r.Node == n.id {
				item.Enabled++
			}
		}
		slices.Sort(item.Models)
		d.Nodes = append(d.Nodes, item)
	}
	slices.SortFunc(d.Nodes, func(a, b NodeSummary) int { return strings.Compare(a.Name, b.Name) })
	return d
}

// Reconcile a reconnect against the server's durable selection. A node
// may still have a formerly selected configuration after a partition.
func (c *Control) reconcile(n *node) {
	if !c.changes.TryLock() {
		return
	}
	defer c.changes.Unlock()
	c.mu.RLock()
	registered := c.nodes[n.id] == n
	c.mu.RUnlock()
	if !registered {
		return
	}
	n.mu.RLock()
	models := slices.Clone(n.state.Models)
	n.mu.RUnlock()
	if n.local != nil {
		state, err := n.local.Snapshot(c.ctx)
		if err != nil {
			return
		}
		models = state.Models
	}
	for _, v := range models {
		if err := c.adopt(n.id, v); err != nil {
			c.mu.Lock()
			c.problem = err.Error()
			c.mu.Unlock()
			desktop.Changed("nodes")
			continue
		}
		c.mu.RLock()
		route := c.routeFor(n.id, v.Key)
		c.mu.RUnlock()
		enabled := route.ID != ""
		if enabled == v.Enabled && (!enabled || route.ID == v.apiName()) {
			continue
		}
		ctx, cancel := context.WithTimeout(c.ctx, 8*time.Second)
		_, err := n.call(ctx, Action{Op: "enable", Key: v.Key, Enabled: enabled, Value: route.ID})
		if err == nil && n.local == nil {
			n.update(ctx)
		}
		cancel()
	}
}

func (c *Control) get(id string) (*node, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	n := c.nodes[id]
	if n == nil {
		return nil, errors.New("Unknown node")
	}
	return n, nil
}
func (c *Control) Snapshot(ctx context.Context, id string) (State, error) {
	desktop.Watch(ctx, "node:"+id, "routes")
	n, err := c.get(id)
	if err != nil {
		return State{}, err
	}
	var s State
	if n.local != nil {
		s, err = n.local.Snapshot(ctx)
	} else {
		n.mu.RLock()
		s = n.state
		s.Models = slices.Clone(s.Models)
		s.Problem = n.problem
		n.mu.RUnlock()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	c.decorate(id, s.Models)
	s.NodeID = id
	s.Endpoint = c.api.Endpoint
	s.Draining = c.draining || s.Draining
	return s, err
}

func (c *Control) Activity(ctx context.Context) []Event {
	desktop.Watch(ctx, "nodes", "models", "routes")
	var events []Event
	for _, n := range c.Directory(ctx).Nodes {
		s, err := c.Snapshot(ctx, n.ID)
		if err != nil {
			continue
		}
		for _, event := range s.Activity {
			event.Node = n.Name
			event.NodeID = n.ID
			events = append(events, event)
		}
	}
	slices.SortStableFunc(events, func(a, b Event) int { return strings.Compare(b.Time, a.Time) })
	return events
}

func (c *Control) Probe(ctx context.Context, s NodeSettings) (string, error) {
	ssh := s.ssh()
	platform, err := ssh.Platform(ctx, true)
	if err != nil {
		return "", err
	}
	installed, err := ssh.Installed(ctx, installation())
	if err != nil || !installed {
		return platform, err
	}
	n, err := connect(ctx, ssh)
	if err != nil {
		return "", err
	}
	defer n.link.cancel()
	return "Existing agent · " + platform + " · " + n.state.Cache, nil
}

func (c *Control) AddNode(ctx context.Context, s NodeSettings) (string, error) {
	c.changes.Lock()
	defer c.changes.Unlock()
	if strings.TrimSpace(s.Name) == "" || len(s.Name) > 80 {
		return "", errors.New("Enter a node name")
	}
	if s.Cache == "" {
		s.Cache = "~/.cache/huggingface/hub"
	}
	h := host{Cache: s.Cache, Port: "8000"}
	if err := h.validate(); err != nil {
		return "", err
	}
	n := &node{id: "local", name: strings.TrimSpace(s.Name), problem: "Connecting…"}
	var encoded string
	if s.Host != "" {
		n.id = randomID()[:16]
		n.ssh = s.ssh()
		b, err := json.Marshal(n.ssh)
		if err != nil {
			return "", err
		}
		encoded = string(b)
	}
	c.mu.RLock()
	for _, other := range c.nodes {
		if n.id == other.id || n.name == other.name || n.ssh.Host != "" && n.ssh == other.ssh {
			c.mu.RUnlock()
			return "", errors.New("This node or name is already registered")
		}
	}
	c.mu.RUnlock()
	config, err := json.Marshal(h)
	if err != nil {
		return "", err
	}
	if n.id == "local" {
		if runtime.GOOS != "linux" {
			return "", errors.New("Local nodes require Linux and Docker")
		}
		if _, err := command(ctx, "docker", "info", "--format", "{{.ServerVersion}}"); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(desktop.DataDir(), "models.yaml"), config, 0600); err != nil {
			return "", err
		}
		if s.Token != "" {
			dir := filepath.Join(desktop.DataDir(), "secrets")
			if err := os.MkdirAll(dir, 0700); err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(dir, "hf_token"), []byte(s.Token), 0600); err != nil {
				return "", err
			}
		}
	} else {
		req := desktop.InstallRequest{Host: installation(), Op: "install", Config: string(config), Settings: map[string]string{"cache": s.Cache}}
		if s.Token != "" {
			req.Secrets = map[string]string{"hf_token": s.Token}
		}
		if !s.Adopt {
			if err := desktop.Provision(ctx, n.ssh, req); err != nil {
				return "", err
			}
		}
		tested, err := connect(ctx, n.ssh)
		if err != nil {
			return "", err
		}
		defer tested.link.cancel()
		n.fingerprint = tested.fingerprint
		n.state.Cache = tested.state.Cache
		if err := c.uniqueAgent(n, ""); err != nil {
			return "", err
		}
		if s.Adopt && s.Token != "" {
			if _, err := tested.call(ctx, Action{Op: "configure", Value: s.Token}); err != nil {
				return "", err
			}
		}
	}
	if _, err := c.db.Exec("INSERT INTO nodes(id,name,ssh,fingerprint,cache) VALUES(?,?,?,?,?)", n.id, n.name, encoded, n.fingerprint, n.state.Cache); err != nil {
		return "", err
	}
	if n.id == "local" {
		c.start(n)
	}
	c.mu.Lock()
	c.nodes[n.id] = n
	if n.id != "local" {
		c.start(n)
	}
	c.mu.Unlock()
	if n.local != nil {
		state, _ := n.local.Snapshot(ctx)
		for _, v := range state.Models {
			if v.Enabled {
				n.local.Enable(v.Key, false)
			}
		}
	}
	if n.local != nil {
		for _, v := range n.state.Models {
			if err := c.adopt(n.id, v); err != nil {
				return "", err
			}
		}
	}
	desktop.Changed("nodes")
	return n.id, nil
}

func (c *Control) Act(ctx context.Context, id string, a Action) (Reply, error) {
	n, err := c.get(id)
	if err != nil {
		return Reply{}, err
	}
	c.mu.RLock()
	draining := c.draining
	c.mu.RUnlock()
	if draining {
		return Reply{}, errors.New("Server is updating")
	}
	if a.Op == "enable" && !a.Enabled {
		c.mu.RLock()
		var selected Route
		for _, r := range c.routes {
			if r.Node == id && r.Key == a.Key {
				selected = r
				break
			}
		}
		c.mu.RUnlock()
		if selected.Node != "" {
			return Reply{}, c.Withdraw(ctx, selected)
		}
	}
	if a.Op == "enable" {
		c.changes.Lock()
		defer c.changes.Unlock()
		if current, e := c.get(id); e != nil || current != n {
			return Reply{}, errors.New("Node changed. Try again.")
		}
		return Reply{}, c.selectRoute(ctx, n, a)
	}
	if a.Op == "save" || a.Op == "install" || a.Op == "snapshot" || a.Op == "configure" || a.Op == "detach" || a.Op == "resume" {
		return Reply{}, errors.New("Use the node snapshot")
	}
	if a.Op == "delete" || a.Op == "remove" {
		c.changes.Lock()
		defer c.changes.Unlock()
		c.mu.RLock()
		for _, r := range c.routes {
			if r.Node == id && r.Key == a.Key {
				c.mu.RUnlock()
				return Reply{}, errors.New("Withdraw the installation first")
			}
		}
		c.mu.RUnlock()
	}
	n.operations.RLock()
	defer n.operations.RUnlock()
	if current, e := c.get(id); e != nil || current != n {
		return Reply{}, errors.New("Node changed. Try again.")
	}
	reply, err := n.call(ctx, a)
	if n.local == nil && a.Op != "search" && a.Op != "references" && a.Op != "recommend" && a.Op != "preview" {
		n.update(ctx)
	}
	return reply, err
}

func (c *Control) selectRoute(ctx context.Context, n *node, a Action) error {
	reply, err := n.call(ctx, Action{Op: "snapshot"})
	if err != nil {
		return err
	}
	i := slices.IndexFunc(reply.State.Models, func(m Model) bool { return m.Key == a.Key })
	if i < 0 {
		return errors.New("Unknown configuration")
	}
	v := reply.State.Models[i]
	c.mu.RLock()
	alias := a.Value
	if alias == "" {
		alias = v.apiName()
	}
	if !validAlias(alias) {
		c.mu.RUnlock()
		return errors.New("Enter a valid API name")
	}
	previous := c.routes[alias]
	current := c.routeFor(n.id, a.Key)
	c.mu.RUnlock()
	if a.Value != "" && previous.Node != "" && previous != current {
		return errors.New("That API name is already published")
	}
	if !a.Enabled && (previous.Node != n.id || previous.Key != a.Key) {
		return errors.New("The selected configuration changed")
	}
	if _, err := n.call(ctx, a); err != nil {
		return err
	}
	if a.Enabled {
		_, err = c.db.Exec("INSERT OR REPLACE INTO routes(model,node,configuration) VALUES(?,?,?)", alias, n.id, a.Key)
	} else {
		_, err = c.db.Exec("DELETE FROM routes WHERE model=?", alias)
	}
	if err != nil {
		n.call(ctx, Action{Op: "enable", Key: a.Key, Enabled: current.ID != "", Value: current.ID})
		return err
	}
	c.mu.Lock()
	if a.Enabled {
		delete(c.routes, current.ID)
		c.routes[alias] = Route{ID: alias, Node: n.id, Key: a.Key}
	} else {
		delete(c.routes, alias)
	}
	c.mu.Unlock()
	desktop.Changed("routes", "nodes")
	if previous.Node != "" && previous.Node != n.id {
		old, _ := c.get(previous.Node)
		if old != nil {
			if _, err := old.call(ctx, Action{Op: "enable", Key: previous.Key}); err != nil {
				n.update(ctx)
				return fmt.Errorf("API switched. The previous node will update when it reconnects: %w", err)
			}
			old.update(ctx)
		}
	}
	return n.update(ctx)
}

func (c *Control) drain() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.draining = true
	for _, n := range c.nodes {
		if n.local != nil {
			n.local.drain()
		}
	}
	desktop.Changed("nodes")
}
func (c *Control) idle() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, n := range c.nodes {
		if n.local != nil && !n.local.idle() {
			return false
		}
	}
	return c.server == nil || c.server.active.Load() == 0
}
func (c *Control) ServiceShutdown() error {
	c.cancel()
	if c.server != nil {
		c.server.Close()
	}
	for _, n := range c.nodes {
		if n.local != nil {
			n.local.ServiceShutdown()
		}
	}
	c.work.Wait()
	return nil
}
