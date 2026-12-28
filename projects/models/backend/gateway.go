package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"time"
)

type engine interface {
	start(context.Context, Model) (string, error)
	stop(context.Context, string) error
	recover(context.Context, map[string]*Model) (map[string]string, error)

	alive(context.Context, string) bool
}

type request struct {
	id, action string
}

func (m *Library) recover(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	running, err := m.engine.recover(ctx, m.models)
	if err != nil {
		return err
	}
	m.running = running
	for id := range running {
		m.models[id].Status = "Running"
	}
	return nil
}
func (m *Library) restorePinned() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, v := range m.models {
		if v.Enabled && v.Policy == "Keep loaded" && m.running[id] == "" {
			m.job(id, "Start", func(ctx context.Context) error {
				_, release, err := m.acquire(ctx, id, "Start")
				if err == nil {
					release()
				}
				return err
			})
		}
	}
}

// A single FIFO controls both UI operations and inference. A lease lasts
// through the last streamed byte. Only the head may start a transition,
// so requests that arrive during a load share its outcome.
func (m *Library) acquire(ctx context.Context, id, action string) (string, func(), error) {
	q := &request{id, action}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.draining && action == "" {
		return "", nil, errors.New("Server is updating")
	}
	m.queue = append(m.queue, q)
	m.notify()
	defer func() {
		m.queue = slices.DeleteFunc(m.queue, func(r *request) bool { return r == q })
		m.notify()
	}()
	for {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		v := m.models[id]
		if v == nil || action == "" && !v.Enabled || action != "Unload" && !m.cached(v.ID, v.Commit) {
			return "", nil, errors.New("Model is unavailable")
		}
		if !m.switching && m.queue[0] == q {
			if action != "Unload" && m.running[id] != "" {
				v.Requests++
				return m.running[id], func() {
					m.mu.Lock()
					defer m.mu.Unlock()
					m.models[id].Requests--
					m.notify()
				}, nil
			}
			victims, err := m.evict(v, action)
			if err != nil {
				return "", nil, err
			}
			busy := false
			for _, other := range victims {
				if m.models[other].Requests > 0 {
					busy = true
				}
			}
			if !busy {
				m.switching = true
				// A disconnected client must not cancel a load shared with other callers.
				loadCtx := ctx
				if action == "" {
					loadCtx = m.ctx
				}
				err := m.transition(loadCtx, v, action, victims)
				m.switching = false
				if err != nil {
					v.Problem = err.Error()
					m.record(v.ID, err.Error())
					for _, r := range m.queue {
						if r.id == id && r.action == "" {
							r.action = "Failed"
						}
					}
					return "", nil, err
				}
				if action == "Unload" {
					return "", func() {}, nil
				}
				continue
			}
		}
		ch := m.changed
		m.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-ch:
		}
		m.mu.Lock()
		if q.action == "Failed" {
			return "", nil, errors.New(m.models[id].Problem)
		}
	}
}

func (m *Library) evict(v *Model, action string) ([]string, error) {
	if action == "Unload" {
		return []string{v.Key}, nil
	}
	var victims []string
	memory := v.Memory
	ids := make([]string, 0, len(m.running))
	for id := range m.running {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		other := m.models[id]
		if !overlaps(v.Devices, other.Devices) {
			continue
		}
		if v.Policy == "Shared" && other.Policy == "Shared" && memory+other.Memory <= 100 {
			memory += other.Memory
			continue
		}
		if other.Policy == "Keep loaded" && other.Enabled && action == "" {
			return nil, fmt.Errorf("%s is pinned. Unload it or change its policy", id)
		}
		victims = append(victims, id)
	}
	return victims, nil
}

// Docker operations can take minutes. Release the lock so the UI, health
// checks and cancellation stay responsive while the queue remains fenced.
func (m *Library) transition(ctx context.Context, v *Model, action string, victims []string) error {
	for _, id := range victims {
		old := m.models[id]
		old.Status = "Unloading"
		m.notify()
		m.mu.Unlock()
		err := m.engine.stop(ctx, id)
		m.mu.Lock()
		if err != nil {
			old.Status = "Running"
			return err
		}
		delete(m.running, id)
		old.Started = ""
		old.Status = "Unloaded"
		m.record(old.ID, "Unloaded "+old.Name)
	}
	if action == "Unload" {
		return nil
	}
	v.Status = "Starting"
	v.Problem = ""
	m.record(v.ID, "Starting "+v.Engine+" · "+v.Name)
	started := time.Now()
	timeout := 570 * time.Second
	if action == "Start" {
		timeout = time.Hour
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	model := *v
	m.mu.Unlock()
	addr, err := m.engine.start(ctx, model)
	m.mu.Lock()
	if err == nil && addr == "" {
		err = errors.New("Engine did not provide an endpoint")
	}
	if err != nil {
		v.Status = "Unloaded"
		return err
	}
	m.running[v.Key] = addr
	v.Status = "Running"
	v.Started = time.Now().UTC().Format(time.RFC3339)
	if !v.Tested {
		v.Tested = true
		if err := m.store(v); err != nil {
			v.Tested = false
			return err
		}
	}
	m.record(v.ID, "Ready in "+time.Since(started).Round(time.Second).String())
	return nil
}

func apiError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": message, "type": "server_error"}})
}

func inferencePath(path string) bool {
	switch path {
	case "/v1/chat/completions", "/v1/completions", "/v1/embeddings", "/v1/responses", "/v1/messages", "/v1/rerank", "/v1/score":
		return true
	}
	return false
}
func readModel(r *http.Request) (string, error) {
	if r.Method != "POST" {
		return "", errors.New("Expected a POST request")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20+1))
	if err != nil || len(body) > 64<<20 {
		return "", errors.New("Invalid or oversized request")
	}
	var req struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &req) != nil || req.Model == "" {
		return "", errors.New("Expected a JSON body with a model ID")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return req.Model, nil
}

func (m *Library) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "Browser requests are disabled", 403)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/health" {
		w.WriteHeader(200)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/v1/models" {
		m.mu.Lock()
		defer m.mu.Unlock()
		items := []map[string]string{}
		for _, v := range m.models {
			if v.Enabled && m.cached(v.ID, v.Commit) {
				items = append(items, map[string]string{"id": v.ID, "object": "model", "owned_by": "models"})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": items})
		return
	}
	if !inferencePath(r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	id, err := readModel(r)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	m.mu.Lock()
	v := m.route(id)
	if key := r.Header.Get("X-Models-Configuration"); key != "" && v != nil && key != v.Key {
		v = nil
	}
	available := v != nil && m.cached(v.ID, v.Commit)
	var key string
	if available {
		key = v.Key
	}
	draining := m.draining
	m.mu.Unlock()
	if !available {
		apiError(w, 404, "Unknown or disabled model")
		return
	}
	if draining {
		apiError(w, 503, "Server is updating")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 570*time.Second)
	defer cancel()
	addr, release, err := m.acquire(ctx, key, "")
	if err != nil {
		apiError(w, 503, err.Error())
		return
	}
	defer release()
	m.mu.Lock()
	client := r.UserAgent()
	if len(client) > 120 {
		client = client[:120]
	}
	if client == "" {
		client = "Unknown client"
	}
	m.models[key].Client = client
	started := time.Now()
	m.notify()
	m.mu.Unlock()
	target, err := url.Parse(addr)
	if err != nil {
		apiError(w, 502, err.Error())
		return
	}
	r.Header.Del("X-Models-Configuration")
	r.Header.Del("Cookie")
	r.Header.Del("Authorization")
	r.Header.Del("Proxy-Authorization")
	proxy := &httputil.ReverseProxy{
		Rewrite:       func(p *httputil.ProxyRequest) { p.SetURL(target) },
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			apiError(w, 502, "Model connection failed")
			m.mu.Lock()
			defer m.mu.Unlock()
			m.record(id, "Connection failed: "+strings.TrimSpace(err.Error()))
		},
	}
	proxy.ServeHTTP(w, r)
	m.mu.Lock()
	m.models[key].Latency = time.Since(started).Milliseconds()
	m.notify()
	m.mu.Unlock()
}
