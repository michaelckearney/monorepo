package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	desktop "github.com/michaelckearney/monorepo/framework"
)

func (s NodeSettings) ssh() desktop.SSH {
	return desktop.SSH{Host: s.Host, User: s.User, Key: s.Key, Port: s.Port}
}

func (c *Control) NodeSettings(ctx context.Context, id string) (NodeSettings, error) {
	n, err := c.get(id)
	if err != nil {
		return NodeSettings{}, err
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	s := NodeSettings{Name: n.name, Host: n.ssh.Host, User: n.ssh.User, Key: n.ssh.Key, Port: n.ssh.Port, Cache: n.state.Cache}
	if n.local != nil {
		n.local.mu.Lock()
		s.Cache = n.local.cache
		n.local.mu.Unlock()
	}
	return s, nil
}

func (c *Control) uniqueAgent(candidate *node, except string) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for id, n := range c.nodes {
		n.mu.RLock()
		same := n.fingerprint != "" && n.fingerprint == candidate.fingerprint
		n.mu.RUnlock()
		if id != except && same {
			return errors.New("This agent is already connected")
		}
	}
	return nil
}

func (c *Control) EditNode(ctx context.Context, id string, s NodeSettings) error {
	c.changes.Lock()
	defer c.changes.Unlock()
	n, err := c.get(id)
	if err != nil {
		return err
	}
	n.operations.Lock()
	defer n.operations.Unlock()
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || len(s.Name) > 90 {
		return errors.New("Enter a node name")
	}
	if (s.Host == "") != (n.local != nil) {
		return errors.New("Choose the original node type")
	}
	for _, other := range c.nodes {
		if other != n && (other.name == s.Name || s.Host != "" && other.ssh == s.ssh()) {
			return errors.New("This node or name is already registered")
		}
	}
	target := n
	var encoded string
	if n.local == nil {
		target, err = connect(ctx, s.ssh())
		if err != nil {
			return err
		}
		defer target.link.cancel()
		if n.fingerprint != "" && target.fingerprint != n.fingerprint {
			return errors.New("Different agent. Add it as another node.")
		}
		if err := c.uniqueAgent(target, id); err != nil {
			return err
		}
		data, err := json.Marshal(s.ssh())
		if err != nil {
			return err
		}
		encoded = string(data)
	}
	if s.Token != "" || s.ClearToken || s.Cache != "" && s.Cache != target.state.Cache {
		if _, err := target.call(ctx, Action{Op: "configure", Value: s.Token, Enabled: s.ClearToken, Revision: s.Cache, Move: s.Move}); err != nil {
			return err
		}
	}
	if _, err := c.db.Exec("UPDATE nodes SET name=?,ssh=?,fingerprint=? WHERE id=?", s.Name, encoded, target.fingerprint, id); err != nil {
		return err
	}
	c.mu.Lock()
	n.mu.Lock()
	n.name = s.Name
	if n.local == nil {
		n.ssh = s.ssh()
		n.fingerprint = target.fingerprint
		if n.link.cancel != nil {
			n.link.cancel()
		}
		n.link = connection{}
		n.problem = "Connecting…"
	}
	n.mu.Unlock()
	c.mu.Unlock()
	desktop.Changed("nodes", "node:"+id)
	return nil
}

// A route belongs to the control plane. An unreachable agent is reconciled
// when it reconnects, even if the user withdrew the route in the meantime.
func (c *Control) Withdraw(ctx context.Context, route Route) error {
	c.changes.Lock()
	defer c.changes.Unlock()
	c.mu.Lock()
	current := c.routes[route.ID]
	if current.Node != route.Node || current.Key != route.Key || current.Node == "" {
		c.mu.Unlock()
		return errors.New("The selected configuration changed")
	}
	n := c.nodes[route.Node]
	if _, err := c.db.Exec("DELETE FROM routes WHERE model=?", route.ID); err != nil {
		c.mu.Unlock()
		return err
	}
	delete(c.routes, route.ID)
	c.mu.Unlock()
	desktop.Changed("nodes", "routes", "node:"+route.Node)
	if n != nil && (n.local != nil || n.available(current)) {
		_, err := n.call(ctx, Action{Op: "enable", Key: route.Key})
		if n.local == nil {
			n.update(ctx)
		}
		if err != nil {
			return fmt.Errorf("Removed from API. Agent update pending: %w", err)
		}
	}
	return nil
}

func (c *Control) RemoveNode(ctx context.Context, id string, uninstall, deleteData bool) error {
	c.changes.Lock()
	defer c.changes.Unlock()
	n, err := c.get(id)
	if err != nil {
		return err
	}
	n.operations.Lock()
	defer n.operations.Unlock()
	if deleteData && !uninstall || uninstall && n.local != nil {
		return errors.New("Choose a remote agent to uninstall")
	}
	if n.local != nil || uninstall {
		if _, err := n.call(ctx, Action{Op: "detach", Enabled: uninstall, Move: deleteData}); err != nil {
			return err
		}
	}
	if uninstall {
		_, err := n.ssh.Manage(ctx, desktop.InstallRequest{Host: installation(), Op: "uninstall", KeepData: !deleteData})
		if err != nil {
			n.call(ctx, Action{Op: "resume"})
			return err
		}
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM routes WHERE node=?", id); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM nodes WHERE id=?", id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	c.mu.Lock()
	delete(c.nodes, id)
	for key, r := range c.routes {
		if r.Node == id {
			delete(c.routes, key)
		}
	}
	c.mu.Unlock()
	if n.stop != nil {
		n.stop()
	}
	if n.local != nil {
		n.local.ServiceShutdown()
	}
	desktop.Changed("nodes", "routes", "node:"+id)
	return nil
}

func (m *Library) detach(uninstall, deleteData bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.draining || m.switching || len(m.jobs)+len(m.running)+len(m.queue) > 0 {
		return errors.New("Finish downloads and unload all models first")
	}
	for _, v := range m.models {
		if v.Requests > 0 || v.Enabled {
			return errors.New("Remove models from the API and finish requests first")
		}
	}
	if deleteData {
		for _, v := range m.models {
			if err := m.clearGenerated(v); err != nil {
				return err
			}
		}
	}
	if uninstall {
		m.draining = true
	}
	return nil
}

func (m *Library) cachePreview(value string) (string, error) {
	path, err := cachePath(value)
	if err != nil {
		return "", err
	}
	m.scanMu.Lock()
	defer m.scanMu.Unlock()
	if m.hub == nil {
		return "", errors.New("Node unavailable")
	}
	next := *m.hub
	next.cache = path
	items, err := next.scan()
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var missing []string
	for _, old := range m.snapshots {
		if old.Complete && !slices.ContainsFunc(items, func(s Snapshot) bool { return s.ID == old.ID && s.Commit == old.Commit && s.Complete }) {
			missing = append(missing, old.ID+" · "+old.Commit[:12])
		}
	}
	if len(missing) == 0 {
		return "All downloaded revisions are present.", nil
	}
	return "Missing from this location: " + strings.Join(missing, ", "), nil
}

func (m *Library) configure(a Action) error {
	m.scanMu.Lock()
	defer m.scanMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub == nil || m.draining {
		return errors.New("Node unavailable")
	}
	if a.Enabled && a.Value != "" {
		return errors.New("Choose whether to replace or clear the token")
	}
	if a.Revision != "" {
		cache, err := cachePath(a.Revision)
		if err != nil {
			return err
		}
		if cache != m.cache {
			if err := m.changeCache(cache, a.Move); err != nil {
				return err
			}
		}
	}
	path := m.hub.token
	if a.Enabled {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if a.Value != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(path), ".token-")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.WriteString(a.Value)
		if closeErr := tmp.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if err := os.Rename(tmp.Name(), path); err != nil {
			return err
		}
	}
	m.record("", "Updated node settings")
	return nil
}

func cachePath(path string) (string, error) {
	if err := (host{Cache: path, Port: "8000"}).validate(); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(home, rest)
	}
	path = filepath.Clean(path)
	if path == "/" || path == home || strings.HasPrefix(home, path+"/") {
		return "", errors.New("Choose a dedicated cache directory")
	}
	return path, nil
}

// Moving uses a same-filesystem rename, preserving the Hub's relative links.
// Switching to a different directory leaves the old cache intact.
func (m *Library) changeCache(path string, move bool) error {
	if m.switching || len(m.jobs)+len(m.running)+len(m.queue) > 0 {
		return errors.New("Finish downloads and unload all models first")
	}
	for _, v := range m.models {
		if v.Enabled || v.Requests > 0 {
			return errors.New("Remove models from the API before changing the cache")
		}
	}
	if strings.HasPrefix(path, m.cache+"/") || strings.HasPrefix(m.cache, path+"/") {
		return errors.New("Choose a separate directory")
	}
	if move {
		info, err := os.Lstat(m.cache)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("Move requires a regular cache directory")
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return errors.New("Move requires a new directory on the same filesystem")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.Rename(m.cache, path); err != nil {
			return err
		}
	} else if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	rollback := func(err error) error {
		if move {
			return errors.Join(err, os.Rename(path, m.cache))
		}
		return err
	}
	tmp, err := os.CreateTemp(path, ".write-check-")
	if err != nil {
		return rollback(err)
	}
	tmp.Close()
	os.Remove(tmp.Name())
	h := *m.hub
	h.cache = path
	items, err := h.scan()
	if err != nil {
		return rollback(err)
	}
	for i := range items {
		if err := m.db.QueryRow("SELECT EXISTS(SELECT 1 FROM offline WHERE model=? AND revision=?)", items[i].ID, items[i].Commit).Scan(&items[i].Offline); err != nil {
			return rollback(err)
		}
	}
	for _, old := range m.snapshots {
		if old.Offline && !slices.ContainsFunc(items, func(s Snapshot) bool { return old.ID == s.ID && old.Commit == s.Commit && s.Complete }) {
			return rollback(errors.New("The new cache is missing a revision marked Keep offline"))
		}
	}
	if _, err := m.db.Exec("INSERT INTO node_settings(id,cache) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET cache=excluded.cache", path); err != nil {
		return rollback(err)
	}
	m.cache = path
	m.hub.cache = path
	if d, ok := m.engine.(docker); ok {
		d.cache = path
		m.engine = d
	}
	m.snapshots = items
	m.cacheBytes = 0
	for _, s := range items {
		m.cacheBytes += s.privateBytes
	}
	m.notify()
	return nil
}
