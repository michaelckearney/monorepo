package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/coder/websocket"
)

// The messages on a page's socket. The page's first message is hello, which
// names the client: one page load. After it, the page sends calls and
// cancels, and the server sends results and events.
type incoming struct {
	T      string            `json:"t"`
	Client string            `json:"client,omitempty"`
	Call   string            `json:"call,omitempty"`
	ID     uint32            `json:"id,omitempty"`
	Name   string            `json:"name,omitempty"`
	Args   []json.RawMessage `json:"args,omitempty"`
}

type result struct {
	T     string          `json:"t"`
	Call  string          `json:"call"`
	OK    bool            `json:"ok"`
	Value any             `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
	Kind  string          `json:"kind,omitempty"`
	Cause json.RawMessage `json:"cause,omitempty"`
}

type event struct {
	T    string          `json:"t"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

// conn is one page's socket. What is sent to it waits in a queue that one
// goroutine writes out, so a slow page never holds up the rest. A message
// with a key replaces the one with the same key still waiting: a new frame
// of a tab, sent before the old one went out, takes its place.
type conn struct {
	client string
	ws     *websocket.Conn

	mu      sync.Mutex
	queue   []queued
	wake    chan struct{}
	done    chan struct{}
	calls   map[string]context.CancelFunc
	closing bool
}

type queued struct {
	key string
	msg []byte
}

type clientKey struct{}

// Client is the page load a call came from, or "" outside a call.
func Client(ctx context.Context) string {
	c, _ := ctx.Value(clientKey{}).(string)
	return c
}

// maxQueue is how many messages may wait for one page before it counts as
// gone: its socket is closed, and it reconnects.
const maxQueue = 4096

func (c *conn) send(key string, msg []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing {
		return
	}
	if key != "" {
		for i := range c.queue {
			if c.queue[i].key == key {
				c.queue[i].msg = msg
				return
			}
		}
	}
	if len(c.queue) >= maxQueue {
		c.closing = true
		go c.ws.Close(websocket.StatusPolicyViolation, "too far behind")
		return
	}
	c.queue = append(c.queue, queued{key, msg})
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *conn) writer(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		}
		for {
			c.mu.Lock()
			if len(c.queue) == 0 {
				c.mu.Unlock()
				break
			}
			q := c.queue[0]
			c.queue = c.queue[1:]
			c.mu.Unlock()
			if c.ws.Write(ctx, websocket.MessageText, q.msg) != nil {
				return
			}
		}
	}
}

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(64 << 20)
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var hello incoming
	_, raw, err := ws.Read(r.Context())
	if err != nil || json.Unmarshal(raw, &hello) != nil || hello.T != "hello" || hello.Client == "" {
		ws.Close(websocket.StatusPolicyViolation, "say hello first")
		return
	}
	c := &conn{client: hello.Client, ws: ws, wake: make(chan struct{}, 1), done: make(chan struct{}), calls: map[string]context.CancelFunc{}}
	s.mu.Lock()
	if old := s.clients[c.client]; old != nil {
		old.ws.Close(websocket.StatusGoingAway, "the page connected again")
	}
	s.clients[c.client] = c
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.clients[c.client] == c {
			delete(s.clients, c.client)
		}
		s.mu.Unlock()
		c.mu.Lock()
		c.closing = true
		for _, stop := range c.calls {
			stop()
		}
		c.mu.Unlock()
	}()
	go c.writer(ctx)
	callCtx := context.WithValue(ctx, clientKey{}, c.client)
	for {
		_, raw, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m incoming
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		switch m.T {
		case "call":
			cctx, stop := context.WithCancel(callCtx)
			c.mu.Lock()
			c.calls[m.Call] = stop
			c.mu.Unlock()
			go func() {
				v, err := s.methods.call(cctx, m.ID, m.Name, m.Args)
				c.mu.Lock()
				delete(c.calls, m.Call)
				c.mu.Unlock()
				stop()
				res := result{T: "result", Call: m.Call, OK: err == nil, Value: v}
				if err != nil {
					res.Error = err.Error()
					var ce *CallError
					if errors.As(err, &ce) {
						res.Kind, res.Cause = ce.Kind, ce.Cause
					}
				}
				b, merr := json.Marshal(res)
				if merr != nil {
					b, _ = json.Marshal(result{T: "result", Call: m.Call, Error: "the result can't be sent: " + merr.Error()})
				}
				c.send("", b)
			}()
		case "cancel":
			c.mu.Lock()
			if stop := c.calls[m.Call]; stop != nil {
				stop()
			}
			c.mu.Unlock()
		}
	}
}

func (s *Server) closeClients() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.clients {
		c.ws.Close(websocket.StatusGoingAway, "the server is stopping")
	}
}

func (s *Server) each(fn func(*conn)) {
	s.mu.Lock()
	all := make([]*conn, 0, len(s.clients))
	for _, c := range s.clients {
		all = append(all, c)
	}
	s.mu.Unlock()
	for _, c := range all {
		fn(c)
	}
}

func encodeEvent(name string, data any) []byte {
	d, err := json.Marshal(data)
	if err != nil {
		d = []byte("null")
	}
	b, _ := json.Marshal(event{T: "event", Name: name, Data: d})
	return b
}

// Emit sends an event to every page.
func Emit(name string, data any) { EmitLatest("", name, data) }

// EmitLatest sends an event to every page, in place of the one with the
// same key that has not gone out yet. An empty key replaces nothing.
func EmitLatest(key, name string, data any) {
	cur := running()
	if cur == nil {
		return
	}
	b := encodeEvent(name, data)
	cur.each(func(c *conn) { c.send(key, b) })
}

// EmitTo sends an event to one page, by its client.
func EmitTo(client, name string, data any) {
	cur := running()
	if cur == nil {
		return
	}
	cur.mu.Lock()
	c := cur.clients[client]
	cur.mu.Unlock()
	if c != nil {
		c.send("", encodeEvent(name, data))
	}
}

// running is the server, if it is running.
func running() *Server {
	currentMu.Lock()
	defer currentMu.Unlock()
	return current
}

// CallByID calls a method of the running server's services by its ID, with
// its arguments as JSON, as a page's call does: what a live function's
// watch calls each time.
func CallByID(ctx context.Context, id uint32, args []json.RawMessage) (any, error) {
	cur := running()
	if cur == nil {
		return nil, errors.New("the server is not running")
	}
	return cur.methods.call(ctx, id, "", args)
}
