// Package discord is the Messaging adapter for Discord, over its REST API.
// Discord sends a bot messages only over its gateway's websocket, so the
// harness polls the channels instead.
//
// A thread is a Discord thread started from a message, and Discord gives
// such a thread the message's own id. So a thread is named by its first
// message, as a Slack thread is by its first message's ts: Thread is the
// first message's id, and replies go in the thread, which Post starts the
// first time.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Client is one Discord server. API is https://discord.com/api/v10 unless
// harness.yaml says otherwise. Channels are the ones harness.yaml lists, by
// name, as events and posts name them.
type Client struct {
	API, Server string
	Channels    []string
	Secret      platform.Secret
	HTTP        *http.Client

	mu     sync.Mutex
	ids    map[string]string // channel id by name
	names  map[string]string // channel name by id
	selfID string
}

func New(api, server string, channels []string, secret platform.Secret) *Client {
	if api == "" {
		api = "https://discord.com/api/v10"
	}
	return &Client{API: strings.TrimRight(api, "/"), Server: server, Channels: channels, Secret: secret,
		HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// apiError is Discord's error body: code 10003 is an unknown channel, which
// is what posting in a thread not started yet answers.
type apiError struct {
	Status  int
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string { return fmt.Sprintf("discord: %d %s", e.Status, e.Message) }

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	for {
		var body io.Reader
		if in != nil {
			b, _ := json.Marshal(in)
			body = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.API+path, body)
		if err != nil {
			return err
		}
		token, err := c.Secret("discord_bot_token")
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			// Discord says how long to wait, in seconds.
			var rl struct {
				RetryAfter float64 `json:"retry_after"`
			}
			json.Unmarshal(raw, &rl)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration((rl.RetryAfter + 0.1) * float64(time.Second))):
			}
			continue
		}
		if resp.StatusCode >= 300 {
			e := &apiError{Status: resp.StatusCode}
			json.Unmarshal(raw, e)
			if e.Message == "" {
				e.Message = strings.TrimSpace(string(raw))
			}
			return e
		}
		if out != nil {
			return json.Unmarshal(raw, out)
		}
		return nil
	}
}

func unknownChannel(err error) bool {
	var e *apiError
	return errors.As(err, &e) && (e.Code == 10003 || e.Status == http.StatusNotFound)
}

// channels learns the server's channel ids, and the bot's own id.
func (c *Client) channels(ctx context.Context) error {
	c.mu.Lock()
	known := c.ids != nil
	c.mu.Unlock()
	if known {
		return nil
	}
	var list []struct{ ID, Name string }
	if err := c.do(ctx, "GET", "/guilds/"+c.Server+"/channels", nil, &list); err != nil {
		return err
	}
	var me struct{ ID string }
	if err := c.do(ctx, "GET", "/users/@me", nil, &me); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ids, c.names, c.selfID = map[string]string{}, map[string]string{}, me.ID
	for _, ch := range list {
		c.ids[ch.Name], c.names[ch.ID] = ch.ID, ch.Name
	}
	return nil
}

func (c *Client) id(ctx context.Context, channel string) (string, error) {
	if err := c.channels(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	id, ok := c.ids[channel]
	if !ok {
		return "", fmt.Errorf("discord: the server has no #%s", channel)
	}
	return id, nil
}

type message struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	Type      int    `json:"type"`
	Content   string `json:"content"`
	Author    struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Bot      bool   `json:"bot"`
	} `json:"author"`
}

// said is whether a message is something a person wrote: a plain message
// or a reply, not a notice such as "started a thread".
func (m message) said() bool { return m.Type == 0 || m.Type == 19 }

// maxLen is Discord's limit on one message's length.
const maxLen = 2000

// Post sends text to the channel, or to the thread started from the
// message thread names, starting the thread if it has none yet. Text past
// Discord's limit goes in more messages, split between paragraphs.
func (c *Client) Post(ctx context.Context, channel, thread, text string) (platform.Message, error) {
	chID, err := c.id(ctx, channel)
	if err != nil {
		return platform.Message{}, err
	}
	target := chID
	if thread != "" {
		target = thread
	}
	var first message
	for i, part := range split(text) {
		var out message
		err := c.do(ctx, "POST", "/channels/"+target+"/messages", map[string]any{"content": part}, &out)
		if err != nil && thread != "" && i == 0 && unknownChannel(err) {
			if err = c.startThread(ctx, chID, thread); err == nil {
				err = c.do(ctx, "POST", "/channels/"+target+"/messages", map[string]any{"content": part}, &out)
			}
		}
		if err != nil {
			return platform.Message{}, err
		}
		if i == 0 {
			first = out
		}
	}
	return platform.Message{Channel: channel, TS: first.ID, Thread: thread, Text: text, Link: c.link(target, first.ID)}, nil
}

// startThread starts a thread from a message, named after its first line.
func (c *Client) startThread(ctx context.Context, chID, msgID string) error {
	var root message
	if err := c.do(ctx, "GET", "/channels/"+chID+"/messages/"+msgID, nil, &root); err != nil {
		return err
	}
	return c.do(ctx, "POST", "/channels/"+chID+"/messages/"+msgID+"/threads", map[string]any{"name": threadName(root.Content), "auto_archive_duration": 10080}, nil)
}

var mentionRe = regexp.MustCompile(`<(@[!&]?|#)\d+>`)

// threadName is a message's first line without its mentions, which a
// thread's name shows as raw ids.
func threadName(text string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	name = strings.Join(strings.Fields(mentionRe.ReplaceAllString(name, "")), " ")
	if name == "" {
		name = "Thread"
	}
	if r := []rune(name); len(r) > 90 {
		name = string(r[:90]) + "…"
	}
	return name
}

// split breaks text into messages Discord takes, between paragraphs or
// lines where it can.
func split(text string) []string {
	var parts []string
	for len([]rune(text)) > maxLen {
		r := []rune(text)
		cut := string(r[:maxLen])
		at := strings.LastIndex(cut, "\n\n")
		if at < maxLen/2 {
			at = strings.LastIndex(cut, "\n")
		}
		if at < maxLen/2 {
			at = len(cut)
		}
		parts = append(parts, strings.TrimSpace(text[:at]))
		text = strings.TrimSpace(text[at:])
	}
	return append(parts, text)
}

func (c *Client) link(channelID, msgID string) string {
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", c.Server, channelID, msgID)
}

func (c *Client) toMessage(channel, thread string, m message) platform.Message {
	return platform.Message{Channel: channel, TS: m.ID, Thread: thread, User: m.Author.Username, Text: m.Content, Link: c.link(m.ChannelID, m.ID)}
}

// History is the thread's first message, then its replies, oldest first.
func (c *Client) History(ctx context.Context, channel, thread string) ([]platform.Message, error) {
	chID, err := c.id(ctx, channel)
	if err != nil {
		return nil, err
	}
	var root message
	if err := c.do(ctx, "GET", "/channels/"+chID+"/messages/"+thread, nil, &root); err != nil {
		return nil, err
	}
	out := []platform.Message{c.toMessage(channel, thread, root)}
	var replies []message
	if err := c.do(ctx, "GET", "/channels/"+thread+"/messages?limit=100", nil, &replies); err != nil {
		if unknownChannel(err) {
			return out, nil
		}
		return nil, err
	}
	sortByID(replies)
	for _, m := range replies {
		if m.said() {
			out = append(out, c.toMessage(channel, thread, m))
		}
	}
	return out, nil
}

// sortByID puts messages oldest first: Discord lists them newest first, and
// an id grows with time.
func sortByID(ms []message) {
	sort.Slice(ms, func(i, j int) bool {
		if len(ms[i].ID) != len(ms[j].ID) {
			return len(ms[i].ID) < len(ms[j].ID)
		}
		return ms[i].ID < ms[j].ID
	})
}

// snowflake is the smallest Discord id made after t: an id is milliseconds
// since 2015, shifted left 22 bits.
func snowflake(t time.Time) string {
	ms := t.UnixMilli() - 1420070400000
	if ms < 0 {
		ms = 0
	}
	return strconv.FormatUint(uint64(ms)<<22, 10)
}

type thread struct {
	ID       string `json:"id"`
	ParentID string `json:"parent_id"`
}

// watched is each channel harness.yaml lists, with its id, and the threads
// active in them.
func (c *Client) watched(ctx context.Context) (map[string]string, []thread, error) {
	if err := c.channels(ctx); err != nil {
		return nil, nil, err
	}
	byID := map[string]string{}
	c.mu.Lock()
	for _, name := range c.Channels {
		if id, ok := c.ids[name]; ok {
			byID[id] = name
		}
	}
	c.mu.Unlock()
	var active struct {
		Threads []thread `json:"threads"`
	}
	if err := c.do(ctx, "GET", "/guilds/"+c.Server+"/threads/active", nil, &active); err != nil {
		return nil, nil, err
	}
	threads := slices.DeleteFunc(active.Threads, func(t thread) bool { _, ok := byID[t.ParentID]; return !ok })
	return byID, threads, nil
}

// Poll is the messages people wrote since a time, in the channels
// harness.yaml lists and the threads in them. A message in a thread is in
// that thread; one in a channel starts its own.
func (c *Client) Poll(ctx context.Context, since time.Time) ([]platform.Event, error) {
	byID, threads, err := c.watched(ctx)
	if err != nil {
		return nil, err
	}
	after := snowflake(since)
	c.mu.Lock()
	self := c.selfID
	c.mu.Unlock()
	var events []platform.Event
	read := func(from, channel, thread string) error {
		var ms []message
		if err := c.do(ctx, "GET", "/channels/"+from+"/messages?limit=100&after="+after, nil, &ms); err != nil {
			return err
		}
		sortByID(ms)
		for _, m := range ms {
			if !m.said() || m.Author.Bot || m.Author.ID == self {
				continue
			}
			th := thread
			if th == "" {
				th = m.ID
			}
			events = append(events, platform.Event{ID: "discord-" + m.ID, Kind: platform.MessageCreated, Channel: channel, Thread: th,
				User: m.Author.Username, Text: m.Content, TS: m.ID, Link: c.link(from, m.ID)})
		}
		return nil
	}
	for id, name := range byID {
		if err := read(id, name, ""); err != nil {
			return nil, err
		}
	}
	for _, t := range threads {
		if err := read(t.ID, byID[t.ParentID], t.ID); err != nil {
			return nil, err
		}
	}
	return events, nil
}

// Search looks for messages with every word of the query in the channels
// harness.yaml lists and their active threads, newest 100 of each: a bot
// cannot use Discord's own search.
func (c *Client) Search(ctx context.Context, query string) ([]platform.Message, error) {
	byID, threads, err := c.watched(ctx)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(query))
	var out []platform.Message
	look := func(from, channel, thread string) error {
		var ms []message
		if err := c.do(ctx, "GET", "/channels/"+from+"/messages?limit=100", nil, &ms); err != nil {
			return err
		}
		for _, m := range ms {
			text := strings.ToLower(m.Content)
			if !m.said() || !all(text, words) {
				continue
			}
			th := thread
			if th == "" {
				th = m.ID
			}
			out = append(out, c.toMessage(channel, th, m))
		}
		return nil
	}
	for id, name := range byID {
		if err := look(id, name, ""); err != nil {
			return nil, err
		}
	}
	for _, t := range threads {
		if err := look(t.ID, byID[t.ParentID], t.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func all(text string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// Permalink is a message's link in its channel.
func (c *Client) Permalink(channel, ts string) string {
	c.mu.Lock()
	id := c.ids[channel]
	c.mu.Unlock()
	return c.link(id, ts)
}

var linkRe = regexp.MustCompile(`^https://(?:\w+\.)?discord(?:app)?\.com/channels/(\d+)/(\d+)(?:/(\d+))?/?$`)

// ParseLink reads a message's link, in a channel or in a thread, or a
// thread's link, into a channel and a thread.
func (c *Client) ParseLink(link string) (string, string, bool) {
	m := linkRe.FindStringSubmatch(strings.TrimSpace(link))
	if m == nil || m[1] != c.Server || c.channels(context.Background()) != nil {
		return "", "", false
	}
	c.mu.Lock()
	name, inChannel := c.names[m[2]]
	c.mu.Unlock()
	if inChannel && m[3] != "" {
		return name, m[3], true
	}
	// A thread, or a message in one: the thread's id is its first message's.
	var t thread
	if err := c.do(context.Background(), "GET", "/channels/"+m[2], nil, &t); err != nil {
		return "", "", false
	}
	c.mu.Lock()
	name, ok := c.names[t.ParentID]
	c.mu.Unlock()
	return name, m[2], ok
}

// Webhook is not how Discord sends messages: the harness polls it.
func (c *Client) Webhook(r *http.Request, body []byte) ([]platform.Event, []byte, error) {
	return nil, nil, errors.New("discord sends no webhooks: the harness polls it")
}
