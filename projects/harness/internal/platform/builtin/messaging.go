package builtin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Messaging is the built-in platform's channels and threads. Everything
// you write reaches the bots: there is no one else here to talk to. Each
// message you start a thread with is a new conversation, and the harness
// answers in its thread. Links to it are routes of the app's pages:
// #/messaging/<channel>/<thread>.
type Messaging struct {
	p *Platform

	mu sync.Mutex
	// listening is whether the control plane listens; until it does, what
	// you write waits for it.
	listening bool
}

// Messaging is the platform's messaging.
func (p *Platform) Messaging() *Messaging { return &p.msg }

// Message is one message, as the Messaging page shows it.
type Message struct {
	ID      string `json:"id"`
	Channel string `json:"channel"`
	Thread  string `json:"thread"`
	User    string `json:"user"`
	Text    string `json:"text"`
	Time    string `json:"time"`
	Card    *Card  `json:"card,omitempty"`
	// Replies is how many a thread's first message has.
	Replies int `json:"replies"`
}

// Card is a card, with its files by id, which File reads.
type Card struct {
	Title  string           `json:"title"`
	URL    string           `json:"url"`
	Text   string           `json:"text"`
	Color  int              `json:"color"`
	Files  []CardFile       `json:"files"`
	Button *platform.Button `json:"button,omitempty"`
}

type CardFile struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Caption string `json:"caption"`
}

func (m *Messaging) Post(ctx context.Context, channel, thread, text string) (platform.Message, error) {
	id, err := m.post(ctx, channel, thread, Bot, text, "", true)
	if err != nil {
		return platform.Message{}, err
	}
	return platform.Message{Channel: channel, TS: id, Thread: thread, User: Bot, Text: text, Link: m.Permalink(channel, firstOf(thread, id))}, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// post adds a message, making its channel if it is new.
func (m *Messaging) post(ctx context.Context, channel, thread, user, text, card string, delivered bool) (string, error) {
	channel = strings.TrimPrefix(strings.TrimSpace(channel), "#")
	if channel == "" {
		return "", errors.New("say which channel")
	}
	if thread != "" {
		var root string
		if err := m.p.db.QueryRowContext(ctx, "SELECT thread FROM messages WHERE id = ? AND channel = ?", thread, channel).Scan(&root); err != nil {
			return "", fmt.Errorf("there is no thread %s in #%s", thread, channel)
		}
		if root != "" {
			thread = root
		}
	}
	m.p.db.ExecContext(ctx, "INSERT OR IGNORE INTO channels (name, created) VALUES (?, ?)", channel, stamp())
	res, err := m.p.db.ExecContext(ctx, "INSERT INTO messages (channel, thread, user, text, time, card, delivered) VALUES (?, ?, ?, ?, ?, ?, ?)",
		channel, thread, user, text, stamp(), card, delivered)
	if err != nil {
		return "", err
	}
	id, _ := res.LastInsertId()
	m.p.touch()
	return strconv.FormatInt(id, 10), nil
}

// History is a thread, its first message first; or a channel's last
// messages, oldest first, when thread is empty.
func (m *Messaging) History(ctx context.Context, channel, thread string) ([]platform.Message, error) {
	msgs, err := m.Thread(ctx, channel, thread)
	if thread == "" {
		msgs, err = m.Channel(ctx, channel)
	}
	if err != nil {
		return nil, err
	}
	out := []platform.Message{}
	for _, x := range msgs {
		text := x.Text
		if x.Card != nil {
			text = strings.TrimSpace(x.Card.Title + "\n" + x.Card.Text)
		}
		out = append(out, platform.Message{Channel: x.Channel, TS: x.ID, Thread: x.Thread, User: x.User, Text: text, Link: m.Permalink(x.Channel, firstOf(x.Thread, x.ID))})
	}
	return out, nil
}

const msgCols = "id, channel, thread, user, text, time, card, (SELECT COUNT(*) FROM messages r WHERE r.thread = CAST(messages.id AS TEXT))"

func (m *Messaging) query(ctx context.Context, where string, args ...any) ([]Message, error) {
	rows, err := m.p.db.QueryContext(ctx, "SELECT "+msgCols+" FROM messages WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var x Message
		var id int64
		var card string
		if err := rows.Scan(&id, &x.Channel, &x.Thread, &x.User, &x.Text, &x.Time, &card, &x.Replies); err != nil {
			return nil, err
		}
		x.ID = strconv.FormatInt(id, 10)
		if card != "" {
			x.Card = &Card{}
			fromJSON(card, x.Card)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Channel is a channel's threads: their first messages, the last 200,
// oldest first.
func (m *Messaging) Channel(ctx context.Context, channel string) ([]Message, error) {
	msgs, err := m.query(ctx, "channel = ? AND thread = '' ORDER BY id DESC LIMIT 200", channel)
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, err
}

// Thread is a thread: its first message, then its replies.
func (m *Messaging) Thread(ctx context.Context, channel, thread string) ([]Message, error) {
	return m.query(ctx, "channel = ? AND (id = ? OR thread = ?) ORDER BY id", channel, thread, thread)
}

// Channels are the channels, oldest first.
func (m *Messaging) Channels(ctx context.Context) ([]string, error) {
	rows, err := m.p.db.QueryContext(ctx, "SELECT name FROM channels ORDER BY created, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (m *Messaging) Search(ctx context.Context, q string) ([]platform.Message, error) {
	var where []string
	var args []any
	for _, w := range strings.Fields(q) {
		where = append(where, "LOWER(text || ' ' || card) LIKE ?")
		args = append(args, "%"+strings.ToLower(w)+"%")
	}
	if len(where) == 0 {
		return []platform.Message{}, nil
	}
	msgs, err := m.query(ctx, strings.Join(where, " AND ")+" ORDER BY id DESC LIMIT 50", args...)
	if err != nil {
		return nil, err
	}
	out := []platform.Message{}
	for _, x := range msgs {
		out = append(out, platform.Message{Channel: x.Channel, TS: x.ID, Thread: x.Thread, User: x.User, Text: x.Text, Link: m.Permalink(x.Channel, firstOf(x.Thread, x.ID))})
	}
	return out, nil
}

func (m *Messaging) Permalink(channel, ts string) string {
	return "#/messaging/" + channel + "/" + ts
}

var msgLinkRe = regexp.MustCompile(`#/messaging/([^/\s]+)/(\d+)/?$`)

func (m *Messaging) ParseLink(link string) (string, string, bool) {
	g := msgLinkRe.FindStringSubmatch(link)
	if g == nil {
		return "", "", false
	}
	var root string
	if m.p.db.QueryRow("SELECT thread FROM messages WHERE id = ?", g[2]).Scan(&root) == nil && root != "" {
		return g[1], root, true
	}
	return g[1], g[2], true
}

// Webhook: the built-in platform sends nothing over HTTP.
func (m *Messaging) Webhook(*http.Request, []byte) ([]platform.Event, []byte, error) {
	return nil, nil, errors.New("the built-in messaging has no webhooks")
}

// Listen hands the control plane each message you write and each button
// you press, until ctx ends: first what you wrote while it was not
// listening.
func (m *Messaging) Listen(ctx context.Context, events func(platform.Event), press func(owner bool, id string) string) {
	m.p.mu.Lock()
	m.p.events, m.p.press = events, press
	m.p.mu.Unlock()
	m.mu.Lock()
	m.listening = true
	m.mu.Unlock()
	m.deliver(ctx)
	<-ctx.Done()
	m.mu.Lock()
	m.listening = false
	m.mu.Unlock()
	m.p.mu.Lock()
	m.p.events, m.p.press = nil, nil
	m.p.mu.Unlock()
}

// deliver hands the control plane what you wrote that it has not had.
func (m *Messaging) deliver(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.p.mu.Lock()
	events := m.p.events
	m.p.mu.Unlock()
	if !m.listening || events == nil {
		return
	}
	msgs, err := m.query(ctx, "delivered = 0 ORDER BY id")
	if err != nil {
		return
	}
	for _, x := range msgs {
		m.p.db.ExecContext(ctx, "UPDATE messages SET delivered = 1 WHERE id = ?", x.ID)
		events(platform.Event{ID: "message-" + x.ID, Kind: platform.MessageCreated, Channel: x.Channel, Thread: firstOf(x.Thread, x.ID),
			User: Owner, Text: x.Text, TS: x.ID, Link: m.Permalink(x.Channel, firstOf(x.Thread, x.ID))})
	}
}

// Send is a message you write: a new thread in a channel, or a reply in
// one. It answers the thread's id.
func (m *Messaging) Send(ctx context.Context, channel, thread, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("write something first")
	}
	id, err := m.post(ctx, channel, thread, Owner, text, "", false)
	if err != nil {
		return "", err
	}
	m.deliver(ctx)
	return firstOf(thread, id), nil
}

// Press is you pressing a card's button. It answers what the harness says
// back, which only you see.
func (m *Messaging) Press(id string) (string, error) {
	m.p.mu.Lock()
	press := m.p.press
	m.p.mu.Unlock()
	if press == nil {
		return "", errors.New("the harness is not running")
	}
	return press(true, id), nil
}

// Show posts a card, or replaces the one id names. Its files are kept with
// it.
func (m *Messaging) Show(ctx context.Context, channel, id string, c platform.Card) (string, error) {
	card := Card{Title: c.Title, URL: c.URL, Text: c.Text, Color: c.Color, Button: c.Button, Files: []CardFile{}}
	var old Card
	if id != "" {
		var raw string
		if err := m.p.db.QueryRowContext(ctx, "SELECT card FROM messages WHERE id = ?", id).Scan(&raw); err != nil {
			id = ""
		} else {
			fromJSON(raw, &old)
		}
	}
	for _, f := range c.Files {
		// A file the card had keeps its id.
		kept := int64(0)
		for _, o := range old.Files {
			var data []byte
			if o.Name == f.Name && m.p.db.QueryRowContext(ctx, "SELECT data FROM files WHERE id = ?", o.ID).Scan(&data) == nil && string(data) == string(f.Data) {
				kept = o.ID
			}
		}
		if kept == 0 {
			res, err := m.p.db.ExecContext(ctx, "INSERT INTO files (name, type, data) VALUES (?, ?, ?)", f.Name, f.ContentType, f.Data)
			if err != nil {
				return "", err
			}
			kept, _ = res.LastInsertId()
		}
		card.Files = append(card.Files, CardFile{ID: kept, Name: f.Name, Type: f.ContentType, Caption: f.Caption})
	}
	if id == "" {
		return m.post(ctx, channel, "", Bot, "", jsonOf(card), true)
	}
	_, err := m.p.db.ExecContext(ctx, "UPDATE messages SET card = ? WHERE id = ?", jsonOf(card), id)
	m.p.touch()
	return id, err
}

// Owner is how a message mentions you.
func (m *Messaging) Owner(context.Context) (string, error) { return "@" + Owner, nil }

// File is a card's file.
func (m *Messaging) File(ctx context.Context, id int64) ([]byte, string, error) {
	var data []byte
	var ctype string
	err := m.p.db.QueryRowContext(ctx, "SELECT data, type FROM files WHERE id = ?", id).Scan(&data, &ctype)
	return data, ctype, err
}
