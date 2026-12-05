package fixture

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// slack is a fake Slack: its Web API and Events API webhooks. There are no
// free-form messages: the story sends yours, so every run is the same.
type slack struct {
	base    string // http://127.0.0.1:<port>/slack
	webhook string
	world   *world

	mu   sync.Mutex
	ts   int64
	msgs []slackMsg
}

type slackMsg struct {
	TS     string `json:"ts"`
	Thread string `json:"thread,omitempty"`
	User   string `json:"user"`
	Text   string `json:"text"`
	Bot    bool   `json:"bot"`
}

// channel is the one channel, and the one the harness listens in.
const channel = "general"

func (s *slack) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /slack/api/chat.postMessage", s.auth(s.postMessage))
	mux.HandleFunc("POST /slack/api/conversations.replies", s.auth(s.replies))
	mux.HandleFunc("POST /slack/api/search.messages", s.auth(s.search))
	// A permalink opens the story page at the thread.
	mux.HandleFunc("GET /slack/archives/{channel}/{p}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/#thread-"+strings.TrimPrefix(r.PathValue("p"), "p"), http.StatusSeeOther)
	})
}

func (s *slack) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+slackToken {
			writeJSON(w, map[string]any{"ok": false, "error": "invalid_auth"})
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		h(w, r)
	}
}

func (s *slack) nextTS() string {
	s.ts++
	return fmt.Sprintf("%d.%06d", time.Now().Unix(), s.ts)
}

func (s *slack) thread(ts string) string { return strings.ReplaceAll(ts, ".", "") }

func (s *slack) postMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Channel, Text string
		ThreadTS      string `json:"thread_ts"`
	}
	decode(r, &in)
	if in.Channel != channel {
		writeJSON(w, map[string]any{"ok": false, "error": "channel_not_found"})
		return
	}
	m := slackMsg{TS: s.nextTS(), Thread: in.ThreadTS, User: "harness", Text: in.Text, Bot: true}
	s.msgs = append(s.msgs, m)
	s.world.add("slack", "harness", "#general, in a thread: "+in.Text, in, "thread-"+s.thread(in.ThreadTS))
	s.event(m)
	writeJSON(w, map[string]any{"ok": true, "channel": channel, "ts": m.TS})
}

func (s *slack) replies(w http.ResponseWriter, r *http.Request) {
	var in struct{ Channel, TS string }
	decode(r, &in)
	out := []map[string]string{}
	for _, m := range s.msgs {
		if m.TS == in.TS || m.Thread == in.TS {
			out = append(out, map[string]string{"ts": m.TS, "thread_ts": m.Thread, "user": m.User, "text": m.Text})
		}
	}
	writeJSON(w, map[string]any{"ok": true, "messages": out})
}

// search matches messages that have every word of the query.
func (s *slack) search(w http.ResponseWriter, r *http.Request) {
	var in struct{ Query string }
	decode(r, &in)
	matches := []map[string]any{}
	for _, m := range s.msgs {
		if matchAll(m.Text, in.Query) {
			matches = append(matches, map[string]any{"ts": m.TS, "thread_ts": m.Thread, "user": m.User, "text": m.Text,
				"channel": map[string]string{"name": channel}, "permalink": s.permalink(m.TS)})
		}
	}
	s.world.add("slack", "harness", fmt.Sprintf("searched messages for %q: %d found", in.Query, len(matches)), nil, "")
	writeJSON(w, map[string]any{"ok": true, "messages": map[string]any{"matches": matches}})
}

func (s *slack) permalink(ts string) string {
	return fmt.Sprintf("%s/archives/%s/p%s", s.base, channel, s.thread(ts))
}

// matchAll is whether text has every word of the query, ignoring case.
func matchAll(text, query string) bool {
	text = strings.ToLower(text)
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return strings.TrimSpace(query) != ""
}

// say posts a message as Alex, in a new thread or in thread, and returns
// its ts.
func (s *slack) say(text, thread string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := slackMsg{TS: s.nextTS(), Thread: thread, User: "alex", Text: text}
	s.msgs = append(s.msgs, m)
	where := "#general"
	ref := m.TS
	if thread != "" {
		where, ref = "#general, in a thread", thread
	}
	s.world.add("you", "alex", where+": "+text, nil, "thread-"+s.thread(ref))
	s.event(m)
	return m.TS
}

// event sends the message to the harness as an Events API callback,
// signed with the signing secret as Slack signs it.
func (s *slack) event(m slackMsg) {
	// Alex mentions the app in every message, as a person must for the
	// harness to hear it.
	ev := map[string]any{"type": "app_mention", "channel": channel, "user": m.User, "text": m.Text, "ts": m.TS}
	if m.Thread != "" {
		ev["thread_ts"] = m.Thread
	}
	if m.Bot {
		ev["bot_id"] = "BHARNESS"
	}
	body, _ := json.Marshal(map[string]any{"type": "event_callback", "event": ev})
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(slackSigningSecret))
	fmt.Fprintf(mac, "v0:%s:%s", ts, body)
	go func() {
		req, _ := http.NewRequest("POST", s.webhook, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Slack-Request-Timestamp", ts)
		req.Header.Set("X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			s.world.add("slack", "slack", "the event did not reach the harness: "+err.Error(), nil, "")
			return
		}
		resp.Body.Close()
	}()
}

// threads is #general as threads, for the story page.
type thread struct {
	slackMsg
	ID      string     `json:"id"`
	Replies []slackMsg `json:"replies"`
}

func (s *slack) threads() []*thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*thread
	byTS := map[string]*thread{}
	for _, m := range s.msgs {
		if t := byTS[m.Thread]; m.Thread != "" && t != nil {
			t.Replies = append(t.Replies, m)
			continue
		}
		t := &thread{slackMsg: m, ID: s.thread(m.TS), Replies: []slackMsg{}}
		byTS[m.TS] = t
		out = append(out, t)
	}
	return out
}

// replied is the bot replies in a thread.
func (s *slack) replied(ts string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.msgs {
		if m.Thread == ts && m.Bot {
			out = append(out, m.Text)
		}
	}
	return out
}
