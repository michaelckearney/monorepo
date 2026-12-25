package discord

import (
	"context"
	"encoding/json"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Gateway is Discord's websocket, unless harness.yaml's API says otherwise.
var Gateway = "wss://gateway.discord.gg/?v=10&encoding=json"

// intents are what the bot hears: the server's channels and threads, its
// messages, and what they say, which the bot's Message Content intent in
// Discord's developer portal allows.
const intents = 1<<0 | 1<<9 | 1<<15

type frame struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d,omitempty"`
	S  *int            `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
}

type interaction struct {
	ID            string `json:"id"`
	ApplicationID string `json:"application_id"`
	Type          int    `json:"type"`
	Token         string `json:"token"`
	GuildID       string `json:"guild_id"`
	Member        *struct {
		User user `json:"user"`
	} `json:"member"`
	Data struct {
		CustomID string `json:"custom_id"`
	} `json:"data"`
}

// Listen keeps a connection to Discord's gateway until ctx ends, starting
// a new one whenever Discord closes it. Each message in the server that
// mentions the bot goes to events, in its thread: the one it was written
// in, or, at the top of a channel, the one the bot's reply starts under
// it. Each button pressed goes to press.
func (c *Client) Listen(ctx context.Context, events func(platform.Event), press func(owner bool, id string) string) {
	wait := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := c.connect(ctx, events, press)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		log.Printf("discord: the gateway closed (%v); connecting again in %s", err, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 2*time.Minute)
	}
}

func (c *Client) connect(ctx context.Context, events func(platform.Event), press func(bool, string) string) error {
	if err := c.channels(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, Gateway, nil)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 24)
	read := func() (frame, error) {
		var f frame
		_, data, err := conn.Read(ctx)
		if err == nil {
			err = json.Unmarshal(data, &f)
		}
		return f, err
	}
	send := func(op int, d any) error {
		data, _ := json.Marshal(map[string]any{"op": op, "d": d})
		return conn.Write(ctx, websocket.MessageText, data)
	}
	hello, err := read()
	if err != nil {
		return err
	}
	var h struct {
		Interval int `json:"heartbeat_interval"`
	}
	json.Unmarshal(hello.D, &h)
	token, err := c.Secret("discord_bot_token")
	if err != nil {
		return err
	}
	err = send(2, map[string]any{"token": token, "intents": intents,
		"properties": map[string]string{"os": "linux", "browser": "harness", "device": "harness"}})
	if err != nil {
		return err
	}
	// The heartbeat: Discord closes a connection that misses one. It
	// sends the last event's number, or null before the first.
	var seq atomic.Int64
	seq.Store(-1)
	beat := make(chan struct{}, 1)
	go func() {
		every := time.Duration(h.Interval) * time.Millisecond
		t := time.NewTimer(time.Duration(rand.Float64() * float64(every)))
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-beat:
			}
			var last any
			if n := seq.Load(); n >= 0 {
				last = n
			}
			if send(1, last) != nil {
				cancel()
				return
			}
			t.Reset(every)
		}
	}()
	for {
		f, err := read()
		if err != nil {
			return err
		}
		if f.S != nil {
			seq.Store(int64(*f.S))
		}
		switch f.Op {
		case 1: // Discord asks for a heartbeat now
			select {
			case beat <- struct{}{}:
			default:
			}
		case 7, 9: // reconnect, or the session is no longer valid
			return nil
		case 0:
			switch f.T {
			case "READY":
				log.Printf("discord: connected to the gateway")
			case "MESSAGE_CREATE":
				var m message
				if json.Unmarshal(f.D, &m) == nil {
					if e, ok := c.mention(ctx, m); ok {
						events(e)
					}
				}
			case "INTERACTION_CREATE":
				var i interaction
				if json.Unmarshal(f.D, &i) == nil && i.Type == 3 && i.GuildID == c.Server && i.Member != nil {
					go c.answer(i, press)
				}
			}
		}
	}
}

// mention is a message that mentions the bot, as an event, in its thread.
func (c *Client) mention(ctx context.Context, m message) (platform.Event, bool) {
	c.mu.Lock()
	self := c.selfID
	c.mu.Unlock()
	if m.GuildID != c.Server || !m.said() || m.Author.Bot || m.Author.ID == self ||
		!slices.ContainsFunc(m.Mentions, func(u user) bool { return u.ID == self }) {
		return platform.Event{}, false
	}
	c.mu.Lock()
	name, inChannel := c.names[m.ChannelID]
	c.mu.Unlock()
	if inChannel {
		return platform.Event{ID: "discord-" + m.ID, Kind: platform.MessageCreated, Channel: name, Thread: m.ID,
			User: m.Author.Username, Text: m.text(), Original: m.Content, TS: m.ID, Link: c.link(m.ChannelID, m.ID)}, true
	}
	parent, err := c.parent(ctx, m.ChannelID)
	if err != nil {
		log.Printf("discord: a mention in %s: %v", m.ChannelID, err)
		return platform.Event{}, false
	}
	c.mu.Lock()
	name, ok := c.names[parent]
	c.mu.Unlock()
	if !ok {
		return platform.Event{}, false
	}
	return platform.Event{ID: "discord-" + m.ID, Kind: platform.MessageCreated, Channel: name, Thread: m.ChannelID,
		User: m.Author.Username, Text: m.text(), Original: m.Content, TS: m.ID, Link: c.link(m.ChannelID, m.ID)}, true
}

// parent is the channel a thread is in. A channel made after the harness
// started is learned here too.
func (c *Client) parent(ctx context.Context, id string) (string, error) {
	c.mu.Lock()
	p, ok := c.parents[id]
	c.mu.Unlock()
	if ok {
		return p, nil
	}
	var ch struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		ParentID string `json:"parent_id"`
		Type     int    `json:"type"`
	}
	if err := c.do(ctx, "GET", "/channels/"+id, nil, &ch); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch.Type == 10 || ch.Type == 11 || ch.Type == 12 { // threads
		c.parents[id] = ch.ParentID
		return ch.ParentID, nil
	}
	c.ids[ch.Name], c.names[ch.ID] = ch.ID, ch.Name
	return "", nil
}

// answer answers a pressed button. Discord wants an answer within three
// seconds, so the bot first takes the press without a word; the card
// shows what it did. When press says something, such as why it could not,
// that goes to the person who pressed it only.
func (c *Client) answer(i interaction, press func(bool, string) string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := c.do(ctx, "POST", "/interactions/"+i.ID+"/"+i.Token+"/callback", map[string]any{"type": 6}, nil)
	if err != nil {
		log.Printf("discord: answering a button: %v", err)
		return
	}
	c.mu.Lock()
	owner := c.ownerID != "" && i.Member.User.ID == c.ownerID
	c.mu.Unlock()
	text := press(owner, i.Data.CustomID)
	if strings.TrimSpace(text) == "" {
		return
	}
	err = c.do(ctx, "POST", "/webhooks/"+i.ApplicationID+"/"+i.Token, map[string]any{"content": text, "flags": 64}, nil)
	if err != nil {
		log.Printf("discord: answering a button: %v", err)
	}
}
