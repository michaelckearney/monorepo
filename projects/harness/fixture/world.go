package fixture

import (
	"encoding/json"
	"sync"
	"time"
)

// world is the world log: everything that happens outside the harness, in
// order, from every fake site. It is what the story page shows beside the
// story, so you can check what the harness did with what happened.
type world struct {
	mu      sync.Mutex
	entries []Entry
}

// Entry is one line of the world log.
type Entry struct {
	ID    int    `json:"id"`
	Time  string `json:"time"`
	Site  string `json:"site"`  // slack, github, git, ci, provider, you, harness
	Actor string `json:"actor"` // who did it: alex, harness, ci, a bot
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
