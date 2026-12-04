package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// fake is a small Discord: one server with #general and #random, messages,
// and threads started from messages, which take the message's id.
type fake struct {
	mu      sync.Mutex
	next    int64
	msgs    map[string][]message // by channel or thread id
	threads map[string]string    // parent by thread id
}

const botID = "900"

func newFake() *fake {
	var now int64
	fmt.Sscan(snowflake(time.Now()), &now)
	return &fake{next: now, msgs: map[string][]message{}, threads: map[string]string{}}
}

func (f *fake) add(ch, author string, bot bool, text string) message {
	f.next++
	m := message{ID: fmt.Sprint(f.next), ChannelID: ch, Content: text}
	m.Author.ID, m.Author.Username, m.Author.Bot = author, author, bot
	f.msgs[ch] = append(f.msgs[ch], m)
	return m
}

func (f *fake) serve(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("GET /guilds/1/channels", func(w http.ResponseWriter, r *http.Request) {
		write(w, []map[string]string{{"id": "10", "name": "general"}, {"id": "11", "name": "random"}})
	})
	mux.HandleFunc("GET /users/@me", func(w http.ResponseWriter, r *http.Request) { write(w, map[string]string{"id": botID}) })
	mux.HandleFunc("GET /guilds/1/threads/active", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var ts []thread
		for id, parent := range f.threads {
			ts = append(ts, thread{ID: id, ParentID: parent})
		}
		write(w, map[string]any{"threads": ts})
	})
	mux.HandleFunc("GET /channels/{ch}/messages", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		ch := r.PathValue("ch")
		if _, ok := f.msgs[ch]; !ok && ch != "10" && ch != "11" {
			w.WriteHeader(404)
			write(w, map[string]any{"code": 10003, "message": "Unknown Channel"})
			return
		}
		var after int64
		fmt.Sscan(r.URL.Query().Get("after"), &after)
		out := []message{}
		for i := len(f.msgs[ch]) - 1; i >= 0; i-- { // newest first
			var id int64
			fmt.Sscan(f.msgs[ch][i].ID, &id)
			if id > after {
				out = append(out, f.msgs[ch][i])
			}
		}
		write(w, out)
	})
	mux.HandleFunc("GET /channels/{ch}/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, m := range f.msgs[r.PathValue("ch")] {
			if m.ID == r.PathValue("id") {
				write(w, m)
				return
			}
		}
		w.WriteHeader(404)
		write(w, map[string]any{"code": 10008, "message": "Unknown Message"})
	})
	mux.HandleFunc("POST /channels/{ch}/messages", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		ch := r.PathValue("ch")
		if _, ok := f.msgs[ch]; !ok && ch != "10" && ch != "11" {
			w.WriteHeader(404)
			write(w, map[string]any{"code": 10003, "message": "Unknown Channel"})
			return
		}
		var in struct{ Content string }
		json.NewDecoder(r.Body).Decode(&in)
		if len([]rune(in.Content)) > maxLen {
			t.Errorf("a message of %d characters, past Discord's limit", len([]rune(in.Content)))
		}
		write(w, f.add(ch, botID, true, in.Content))
	})
	mux.HandleFunc("POST /channels/{ch}/messages/{id}/threads", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.threads[r.PathValue("id")] = r.PathValue("ch")
		f.msgs[r.PathValue("id")] = []message{}
		write(w, thread{ID: r.PathValue("id"), ParentID: r.PathValue("ch")})
	})
	mux.HandleFunc("GET /channels/{ch}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		write(w, thread{ID: r.PathValue("ch"), ParentID: f.threads[r.PathValue("ch")]})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestDiscord(t *testing.T) {
	f := newFake()
	srv := f.serve(t)
	c := New(srv.URL, "1", []string{"general"}, func(string) (string, error) { return "token", nil })
	ctx := context.Background()
	start := time.Now().Add(-time.Second)

	ask := f.add("10", "alex", false, "Can you add a greeting?\nIn the README.")
	f.add("11", "alex", false, "not a watched channel")
	f.add("10", "otherbot", true, "a bot's message")

	events, err := c.Poll(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != platform.MessageCreated || events[0].Channel != "general" || events[0].Thread != ask.ID || events[0].User != "alex" {
		t.Fatalf("poll: %+v", events)
	}

	// A reply starts a thread from the ask, named after its first line.
	if _, err := c.Post(ctx, "general", ask.ID, "On it."); err != nil {
		t.Fatal(err)
	}
	if f.threads[ask.ID] != "10" {
		t.Fatalf("no thread started from the ask: %v", f.threads)
	}
	long := strings.Repeat("A paragraph that goes on.\n\n", 120)
	if _, err := c.Post(ctx, "general", ask.ID, long); err != nil {
		t.Fatal(err)
	}
	if n := len(f.msgs[ask.ID]); n < 3 {
		t.Fatalf("a long reply in %d messages, want it split", n)
	}

	// Your answer in the thread is in the thread; the bot's own are not news.
	f.add(ask.ID, "alex", false, "Thanks, make it a wave.")
	events, err = c.Poll(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	var inThread []platform.Event
	for _, e := range events {
		if e.Thread == ask.ID && e.TS != ask.ID {
			inThread = append(inThread, e)
		}
	}
	if len(inThread) != 1 || inThread[0].Text != "Thanks, make it a wave." {
		t.Fatalf("thread events: %+v", inThread)
	}

	h, err := c.History(ctx, "general", ask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if h[0].Text != ask.Content || h[len(h)-1].Text != "Thanks, make it a wave." {
		t.Fatalf("history: first %q, last %q", h[0].Text, h[len(h)-1].Text)
	}

	ch, th, ok := c.ParseLink(c.Permalink("general", ask.ID))
	if !ok || ch != "general" || th != ask.ID {
		t.Fatalf("ParseLink(Permalink) = %q %q %v", ch, th, ok)
	}

	found, err := c.Search(ctx, "greeting README")
	if err != nil || len(found) != 1 {
		t.Fatalf("search: %v %+v", err, found)
	}
}

func TestThreadName(t *testing.T) {
	for in, want := range map[string]string{
		"<@1571312496151764992> add a README section\nmore": "add a README section",
		"hi <@!12> and <@&34> in <#56>":                     "hi and in",
		"<@1>":                                              "Thread",
	} {
		if got := threadName(in); got != want {
			t.Errorf("threadName(%q) = %q, want %q", in, got, want)
		}
	}
}
