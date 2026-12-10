package fixture

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// world is the world log: what you did on the platform, what the bots
// asked the fake provider, and the harness's starts, in order. It is what
// the story page shows beside the story; the app's pages show the rest.
type world struct {
	mu      sync.Mutex
	entries []Entry
}

// Entry is one line of the world log.
type Entry struct {
	ID    int    `json:"id"`
	Time  string `json:"time"`
	Site  string `json:"site"`  // you, provider, harness, story
	Actor string `json:"actor"` // who did it: you, harness, a bot
	Text  string `json:"text"`
	Raw   string `json:"raw,omitempty"` // the payload, for a closer look
	Ref   string `json:"ref,omitempty"` // what it is about, such as gh-3
}

func (w *world) add(site, actor, text string, raw any, ref string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e := Entry{ID: len(w.entries) + 1, Time: time.Now().Format("15:04:05"), Site: site, Actor: actor, Text: text, Ref: ref}
	switch r := raw.(type) {
	case nil:
	case string:
		e.Raw = r
	case []byte:
		e.Raw = string(r)
	default:
		b, _ := json.MarshalIndent(r, "", "  ")
		e.Raw = string(b)
	}
	if len(e.Raw) > 6000 {
		e.Raw = e.Raw[:6000] + "\n…"
	}
	w.entries = append(w.entries, e)
}

// since is the entries after id.
func (w *world) since(id int) []Entry {
	w.mu.Lock()
	defer w.mu.Unlock()
	if id >= len(w.entries) {
		return []Entry{}
	}
	return append([]Entry(nil), w.entries[id:]...)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}
