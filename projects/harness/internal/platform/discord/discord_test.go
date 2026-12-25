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

const ownerID = "700"

func newFake() *fake {
	return &fake{next: 1 << 40, msgs: map[string][]message{}, threads: map[string]string{}}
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
		var in struct {
			Content string
			Embeds  []embed
		}
		if mr, err := r.MultipartReader(); err == nil {
			// A card: its message is payload_json, then its files.
			for {
				part, err := mr.NextPart()
				if err != nil {
					break
				}
				if part.FormName() == "payload_json" {
					json.NewDecoder(part).Decode(&in)
				}
			}
		} else {
			json.NewDecoder(r.Body).Decode(&in)
		}
		if len([]rune(in.Content)) > maxLen {
			t.Errorf("a message of %d characters, past Discord's limit", len([]rune(in.Content)))
		}
		m := f.add(ch, botID, true, in.Content)
		m.Embeds = in.Embeds
		f.msgs[ch][len(f.msgs[ch])-1] = m
		write(w, m)
	})
	mux.HandleFunc("PATCH /channels/{ch}/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		mr, err := r.MultipartReader()
		if err != nil {
			t.Errorf("a card's edit is not multipart: %v", err)
			return
		}
		var in struct{ Embeds []embed }
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			if part.FormName() == "payload_json" {
				json.NewDecoder(part).Decode(&in)
			}
		}
		for i, m := range f.msgs[r.PathValue("ch")] {
			if m.ID == r.PathValue("id") {
				f.msgs[r.PathValue("ch")][i].Embeds = in.Embeds
			}
		}
		write(w, map[string]any{})
	})
	mux.HandleFunc("GET /guilds/1", func(w http.ResponseWriter, r *http.Request) { write(w, map[string]string{"owner_id": ownerID}) })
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
		write(w, map[string]any{"id": r.PathValue("ch"), "parent_id": f.threads[r.PathValue("ch")], "type": 11})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestDiscord(t *testing.T) {
	f := newFake()
	srv := f.serve(t)
	c := New(srv.URL, "1", func(string) (string, error) { return "token", nil })
	ctx := context.Background()
	if err := c.channels(ctx); err != nil {
		t.Fatal(err)
	}
	bot := user{ID: botID, Username: "Sparky", Bot: true}
	said := func(ch, text string, mentions ...user) message {
		m := f.add(ch, "alex", false, text)
		m.GuildID, m.Mentions = "1", mentions
		f.msgs[ch][len(f.msgs[ch])-1] = m
		return m
	}

	// Only a message that mentions the bot is for it, in any channel.
	ask := said("10", "<@900> Can you add a greeting?\nIn the README.", bot)
	e, ok := c.mention(ctx, ask)
	if !ok || e.Kind != platform.MessageCreated || e.Channel != "general" || e.Thread != ask.ID || e.Original != ask.Content || e.User != "alex" || e.Text != "@Sparky Can you add a greeting?\nIn the README." {
		t.Fatalf("mention: %v %+v", ok, e)
	}
	if e, ok := c.mention(ctx, said("11", "<@900> in another channel", bot)); !ok || e.Channel != "random" {
		t.Fatalf("a mention in #random: %v %+v", ok, e)
	}
	if _, ok := c.mention(ctx, said("10", "people talking among themselves")); ok {
		t.Fatal("a message that does not mention the bot reached it")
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

	// A mention in the thread is in the thread.
	reply := said(ask.ID, "Thanks, make it a wave. <@900>", bot)
	if e, ok := c.mention(ctx, reply); !ok || e.Channel != "general" || e.Thread != ask.ID {
		t.Fatalf("a mention in the thread: %v %+v", ok, e)
	}

	h, err := c.History(ctx, "general", ask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if h[0].Text != "@Sparky Can you add a greeting?\nIn the README." || h[len(h)-1].Text != "Thanks, make it a wave. @Sparky" {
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

func TestCard(t *testing.T) {
	f := newFake()
	srv := f.serve(t)
	c := New(srv.URL, "1", func(string) (string, error) { return "token", nil })
	ctx := context.Background()
	f.msgs["12"] = nil
	card := platform.Card{Title: "#5 feat: wave", URL: "https://github.com/a/b/pull/5", Text: "🟡 Ready for your review\n\nIt waves.",
		Button: &platform.Button{ID: "approve:5", Label: "Approve"}, Thread: true,
		Files: []platform.File{{Name: "1.png", ContentType: "image/png", Caption: "After: the wave", Data: []byte("png")}}}
	id, err := c.Show(ctx, "general", "", card)
	if err != nil {
		t.Fatal(err)
	}
	m := f.msgs["10"][len(f.msgs["10"])-1]
	if m.ID != id || len(m.Embeds) != 2 || m.Embeds[1].Title != "After: the wave" || m.Embeds[1].Image.URL != "attachment://1.png" {
		t.Fatalf("the card: %+v", m)
	}
	if f.threads[id] != "10" {
		t.Fatal("no thread under the card")
	}
	// The thread's first message is the card, which a bot reads as text.
	h, err := c.History(ctx, "general", id)
	if err != nil || !strings.Contains(h[0].Text, "#5 feat: wave https://github.com/a/b/pull/5") {
		t.Fatalf("history: %v %+v", err, h)
	}
	card.Text = "🔵 Approved · merging"
	if _, err := c.Show(ctx, "general", id, card); err != nil {
		t.Fatal(err)
	}
	if got := f.msgs["10"][len(f.msgs["10"])-1].Embeds[0].Description; got != card.Text {
		t.Fatalf("the edited card says %q", got)
	}
	if o, _ := c.Owner(ctx); o != "<@700>" {
		t.Fatalf("owner: %q", o)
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
