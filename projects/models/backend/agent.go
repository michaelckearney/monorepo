package backend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

// Only the installed node instance exposes this protocol. The desktop
// server's management socket continues to use its own session token.
var agent *Library

func Routes(mux *http.ServeMux) {
	if agent == nil {
		return
	}
	mux.Handle("/node/", agentHandler(agent, desktop.Authorized))
}

type Action struct {
	Op       string `json:"op"`
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Key      string `json:"key"`
	Value    string `json:"value"`
	Enabled  bool   `json:"enabled"`
	Config   Config `json:"config"`
	Move     bool   `json:"move"`
}

type Reply struct {
	Images     []Image     `json:"images"`
	State      *State      `json:"state"`
	Search     []result    `json:"search"`
	References []Reference `json:"references"`
	Recipes    []Recipe    `json:"recipes"`
	Text       string      `json:"text"`
	Version    string      `json:"version"`
	Problem    string      `json:"problem"`
}

func execute(ctx context.Context, m *Library, a Action) (out Reply, err error) {
	switch a.Op {
	case "cachePreview":
		out.Text, err = m.cachePreview(a.Revision)
	case "configure":
		err = m.configure(a)
	case "resume":
		m.mu.Lock()
		m.draining = false
		m.notify()
		m.mu.Unlock()
	case "detach":
		err = m.detach(a.Enabled, a.Move)
	case "snapshot":
		state, e := m.Snapshot(ctx)
		out.State = &state
		out.Version = desktop.Version()
		err = e
	case "search":
		out.Search, err = m.Search(ctx, a.Value)
	case "references":
		out.References, err = m.References(ctx, a.ID)
	case "recommend":
		out.Recipes, err = m.Recommend(ctx, a.Config)
	case "preview":
		out.Text, err = m.Preview(a.Config)
	case "install":
		err = m.install(a.Config)
	case "save":
		out.Text, err = m.Save(ctx, a.Config)
	case "run":
		err = m.Run(a.Key, a.Value)
	case "enable":
		err = m.publish(a.Key, a.Enabled, a.Value)
	case "delete":
		err = m.Delete(a.Key)
	case "repair":
		err = m.download(a.ID, a.Revision, true)
	case "follow", "unfollow", "dismiss":
		err = m.follow(a)
	case "images":
		out.Images, err = m.images(ctx)
	case "checkImage":
		out.Text, err = registryDigest(ctx, a.Value)
	case "removeImage":
		err = m.removeImage(ctx, a.Value)
	case "download":
		err = m.Download(a.ID, a.Revision)
	case "cancel":
		m.Cancel(a.Key)
	case "refresh":
		err = m.Refresh()
	case "updates":
		err = m.CheckUpdates(ctx)
	case "offline":
		err = m.KeepOffline(a.ID, a.Revision, a.Enabled)
	case "remove":
		err = m.RemoveRevision(a.ID, a.Revision)
	default:
		err = errors.New("Unknown node operation")
	}
	return
}

func agentHandler(m *Library, authorized func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || !authorized(r) || r.Header.Get("Origin") != "" {
			http.Error(w, "Unauthorized", 401)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/node/v1/") {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, "/node")
			m.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/node/action" {
			http.NotFound(w, r)
			return
		}
		var a Action
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&a); err != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		reply, err := execute(r.Context(), m, a)
		if err != nil {
			reply.Problem = err.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	})
}

type connection struct {
	address, token string
	cancel         context.CancelFunc
}
type node struct {
	id, name              string
	ssh                   desktop.SSH
	local                 *Library
	mu                    sync.RWMutex
	link                  connection
	state                 State
	version, problem      string
	lastSeen, fingerprint string
	stop                  context.CancelFunc
	operations            sync.RWMutex
	// Serialize refreshes so a stale poll cannot overwrite a newer result.
	refresh sync.Mutex
}

func (n *node) call(ctx context.Context, a Action) (Reply, error) {
	if n.local != nil {
		return execute(ctx, n.local, a)
	}
	n.mu.RLock()
	link := n.link
	n.mu.RUnlock()
	if link.address == "" {
		return Reply{}, errors.New("Node is offline")
	}
	data, err := json.Marshal(a)
	if err != nil {
		return Reply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", link.address+"/node/action", bytes.NewReader(data))
	if err != nil {
		return Reply{}, err
	}
	req.Header.Set("Authorization", "Bearer "+link.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := nodeHTTP.Do(req)
	if err != nil {
		return Reply{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Reply{}, fmt.Errorf("Node returned %s", resp.Status)
	}
	var reply Reply
	if err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&reply); err != nil {
		return Reply{}, err
	}
	if reply.Problem != "" {
		return Reply{}, errors.New(reply.Problem)
	}
	return reply, nil
}

var nodeHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (n *node) update(ctx context.Context) error {
	n.refresh.Lock()
	defer n.refresh.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	reply, err := n.call(ctx, Action{Op: "snapshot"})
	if err == nil && reply.State == nil {
		err = errors.New("Missing node snapshot")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if err != nil {
		n.problem = err.Error()
		if n.link.cancel != nil {
			n.link.cancel()
			n.link = connection{}
		}
	} else {
		n.state = *reply.State
		n.problem = reply.State.Problem
		n.version = reply.Version
		n.lastSeen = time.Now().UTC().Format(time.RFC3339)
	}
	desktop.Changed("nodes", "node:"+n.id)
	return err
}

func connect(ctx context.Context, ssh desktop.SSH) (*node, error) {
	address, token, cancel, err := ssh.Tunnel(ctx, installation())
	if err != nil {
		return nil, err
	}
	n := &node{ssh: ssh, link: connection{address, token, cancel}, fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(token)))}
	if err := n.update(ctx); err != nil {
		return nil, err
	}
	if n.problem != "" {
		cancel()
		return nil, errors.New(n.problem)
	}
	return n, nil
}

func (n *node) watch(ctx context.Context, c *Control) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		n.operations.RLock()
		n.mu.RLock()
		connected := n.link.address != ""
		ssh := n.ssh
		fingerprint := n.fingerprint
		n.mu.RUnlock()
		if !connected {
			address, token, cancel, err := ssh.Tunnel(ctx, installation())
			if err == nil {
				current := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
				if fingerprint != "" && current != fingerprint {
					cancel()
					err = errors.New("The agent changed. Check the connection in Edit node.")
				} else if fingerprint == "" {
					fingerprint = current
				}
			}
			n.mu.Lock()
			if err == nil {
				n.link = connection{address, token, cancel}
				n.fingerprint = fingerprint
			} else {
				n.problem = err.Error()
			}
			n.mu.Unlock()
			desktop.Changed("nodes")
			connected = err == nil
		}
		success := connected && n.update(ctx) == nil
		if success {
			n.mu.RLock()
			seen, cache := n.lastSeen, n.state.Cache
			n.mu.RUnlock()
			c.db.Exec("UPDATE nodes SET last_seen=?, cache=?, fingerprint=? WHERE id=?", seen, cache, fingerprint, n.id)
		}
		n.operations.RUnlock()
		if success {
			c.reconcile(n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
