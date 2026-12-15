package server

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
)

// proxy is the provider proxy. A container reaches its agent's provider
// only through it, with its session token: the proxy checks the token,
// swaps it for the real credential from the host's secrets, and forwards
// the request. It also reads the usage left from each reply, which the
// scheduler uses.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("agent")
	rt, ok := agent.Get(name)
	if !ok {
		http.Error(w, "no agent "+name, http.StatusNotFound)
		return
	}
	sess := s.sessionFor(r)
	if sess == nil || sess.Task.Agent != name {
		http.Error(w, "no session for this token", http.StatusUnauthorized)
		return
	}
	// The proxy forwards plain HTTP. An agent that asks for a WebSocket,
	// as Codex does, is told so, and uses HTTP.
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "the provider proxy forwards HTTP, not WebSockets", http.StatusUpgradeRequired)
		return
	}
	upstream := s.upstream(name, rt)
	if upstream == "" {
		http.Error(w, "harness.yaml: agents."+name+".api is not set, and "+name+" has no provider of its own", http.StatusBadGateway)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, upstream+"/"+r.PathValue("path"), r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.URL.RawQuery = r.URL.RawQuery
	for k, vs := range r.Header {
		if k != "Authorization" && k != "X-Api-Key" {
			req.Header[k] = vs
		}
	}
	if err := rt.Credential(req, s.agentHost()); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "the provider: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	s.mu.Lock()
	if left, resets, ok := rt.Usage(resp.Header); ok {
		s.usage[name], s.resets[name] = left, resets
		s.changed()
	}
	sess.mu.Lock()
	sess.Record.Provider++
	sess.mu.Unlock()
	s.mu.Unlock()
	for k, vs := range resp.Header {
		w.Header()[k] = vs
	}
	w.WriteHeader(resp.StatusCode)
	// Models stream their replies: pass each piece on as it comes.
	f, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
			if f != nil {
				f.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// agentHost is what an agent's Credential has: the host's secrets, and
// credentials/ in the harness's folder, which no container mounts.
func (s *Server) agentHost() agent.Host {
	return agent.Host{Secret: s.secret, Dir: filepath.Join(s.host.Storage, "credentials")}
}

func (s *Server) upstream(name string, rt agent.Runtime) string {
	if a, ok := s.host.Agents[name]; ok && a.API != "" {
		return strings.TrimRight(a.API, "/")
	}
	return rt.Provider()
}

// readUsage asks each agent's provider what is left, so a task that waits
// for usage starts once the window resets, even with no session running
// to see a reply. A provider with nothing to ask, as Anthropic, says when
// its window resets: once that passes, the reading is dropped, so a task
// that waits starts, and its replies give the next one.
func (s *Server) readUsage(ctx context.Context) {
	s.mu.Lock()
	changed := false
	for name, at := range s.resets {
		if !at.IsZero() && !time.Now().Before(at) {
			delete(s.usage, name)
			delete(s.resets, name)
			changed = true
		}
	}
	var names []string
	for _, b := range s.repo.Bots {
		for _, a := range b.AllAgents() {
			if !slices.Contains(names, a) {
				names = append(names, a)
			}
		}
	}
	s.mu.Unlock()
	for _, name := range names {
		rt, _ := agent.Get(name)
		up := s.upstream(name, rt)
		if rt.UsagePath() == "" || up == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", up+rt.UsagePath(), nil)
		if rt.Credential(req, s.agentHost()) != nil {
			cancel()
			continue
		}
		resp, err := http.DefaultClient.Do(req)
		cancel()
		if err != nil {
			continue
		}
		resp.Body.Close()
		if left, resets, ok := rt.Usage(resp.Header); ok {
			s.mu.Lock()
			changed = changed || s.usage[name] != left
			s.usage[name], s.resets[name] = left, resets
			s.changed()
			s.mu.Unlock()
		}
	}
	if changed {
		s.poke()
	}
}
