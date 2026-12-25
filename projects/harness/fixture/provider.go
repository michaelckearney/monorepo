package fixture

import (
	"encoding/json"
	"fmt"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"net/http"
	"strconv"
	"sync"
)

// provider is the fake model provider the mock agent talks to, through the
// harness's provider proxy. It answers each turn from the story's scripts,
// and reports usage the way a subscription provider's rate-limit replies
// do, so the scheduler's minimum-usage limit has something to read.
type provider struct {
	world *world

	mu   sync.Mutex
	left int // percent of both windows left
}

// Action is one thing the model asks the mock agent to do.
type Action struct {
	Reply string `json:"reply,omitempty"`
	Sh    string `json:"sh,omitempty"`
	Stdin string `json:"stdin,omitempty"`
	Write string `json:"write,omitempty"`
	Text  string `json:"text,omitempty"`
	Fail  string `json:"fail,omitempty"`
	Say   string `json:"say,omitempty"`
}

// Did is an action the agent did, and what came of it.
type Did struct {
	Action Action `json:"action"`
	Output string `json:"output"`
	Exit   int    `json:"exit"`
}

// Turn is one request: the session's context, and the steps so far. The
// provider is stateless, like a real one: each turn carries the history.
type Turn struct {
	History []api.Turn      `json:"history"`
	Bot     string          `json:"bot"`
	Prompt  string          `json:"prompt"`
	Context json.RawMessage `json:"context"`
	Steps   []Did           `json:"steps"`
}

func (p *provider) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /provider/v1/turn", p.auth(p.turn))
	mux.HandleFunc("GET /provider/usage", p.auth(func(w http.ResponseWriter, r *http.Request) {}))
}

func (p *provider) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != providerKey {
			http.Error(w, `{"error":"invalid api key"}`, http.StatusUnauthorized)
			return
		}
		p.mu.Lock()
		left := p.left
		p.mu.Unlock()
		w.Header().Set("X-Usage-Left-5h", strconv.Itoa(left))
		w.Header().Set("X-Usage-Left-Week", strconv.Itoa(left))
		h(w, r)
	}
}

func (p *provider) setLeft(n int) {
	p.mu.Lock()
	p.left = n
	p.mu.Unlock()
	p.world.add("provider", "provider", fmt.Sprintf("usage left is now %d%% of both windows", n), nil, "")
}

func (p *provider) turn(w http.ResponseWriter, r *http.Request) {
	var t Turn
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var c Ctx
	json.Unmarshal(t.Context, &c)
	for _, turn := range t.History {
		if turn.Role == "agent" {
			c.PreviousReplies = append(c.PreviousReplies, turn.Text)
		}
	}
	plan := script(c)
	i := len(t.Steps)
	who := bots[t.Bot]
	if i == 0 {
		p.world.add("provider", who, "a session started: "+c.label(), t.Prompt, c.ref())
	}
	if i >= len(plan) {
		writeJSON(w, map[string]any{"done": true})
		return
	}
	a := plan[i](t.Steps)
	p.world.add("provider", who, fmt.Sprintf("turn %d: %s", i+1, a.summary()), a, c.ref())
	writeJSON(w, map[string]any{"action": a})
}

var bots = map[string]string{"chat": "chat", "implementer": "implementer", "discovery": "discovery", "coordinator": "coordinator"}

func (a Action) summary() string {
	switch {
	case a.Reply != "":
		return a.Reply
	case a.Fail != "":
		return "crash: " + a.Fail
	case a.Write != "":
		return "write " + a.Write
	case a.Sh != "":
		return "$ " + firstLine(a.Sh)
	}
	return a.Say
}
