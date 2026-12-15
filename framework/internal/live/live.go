// Package live keeps the results of a page's live functions current.
//
// A live function is any method of the app's services. When a page watches
// one (useLive), the engine calls it with a context that records what it
// reads: the tables its desktop.Query calls read (found with EXPLAIN), and
// the keys it names with desktop.Watch. Hooks on every database connection
// record which tables each committed transaction wrote, and desktop.Changed
// names keys that changed. The engine calls again only the functions that
// read one of them, compares each new result with the last, and sends the
// page what differs: for a list, one splice of its items; for anything
// else, the whole new value.
//
// The hooks say which tables changed; PRAGMA data_version says when that
// change is visible to other connections. A commit hook fires before the
// commit is complete, so a function called from it could read the data as
// it was and conclude nothing changed. Waiting for data_version to move
// avoids that, and the same counter catches writes from another process,
// which no hook in this one sees: those call every function again.
package live

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
)

// Event is the event every update is sent on.
const Event = "desktop:live"

// Polling intervals. tick bounds how late a write from another process shows;
// settle bounds how long the engine waits for a commit it was told about to
// become visible.
const (
	tick       = 250 * time.Millisecond
	settleStep = 2 * time.Millisecond
	settleMax  = 100 * time.Millisecond
	// A client that has not been heard from in clientTTL is a window that
	// closed or reloaded; its functions are dropped. The page checks in
	// every 15 seconds, and watches again if it was dropped anyway, such as
	// after the machine slept.
	clientTTL = time.Minute
)

// Update is one change to one watch. For a list, Items replace Delete items
// at Start: the page applies it as list.splice(Start, Delete, ...Items).
// Otherwise Value is the whole new result. Version is one more than the
// last version the page saw; anything else means an update was lost, and it
// watches again.
type Update struct {
	Client  string            `json:"client"`
	ID      string            `json:"id"`
	Version int               `json:"version"`
	List    bool              `json:"list"`
	Start   int               `json:"start"`
	Delete  int               `json:"delete"`
	Items   []json.RawMessage `json:"items,omitempty"`
	Value   json.RawMessage   `json:"value,omitempty"`
	Error   string            `json:"error,omitempty"`
}

// Snapshot is a watch's first result.
type Snapshot struct {
	Version int             `json:"version"`
	Value   json.RawMessage `json:"value"`
}

// Call calls a method of the app's services by its ID, with its arguments
// as JSON.
type Call func(ctx context.Context, method uint32, args []json.RawMessage) (any, error)

type key struct{ client, id string }

type sub struct {
	key    key
	method uint32
	args   []json.RawMessage

	// mu is held while the function runs, so a rerun never overlaps the
	// first run or another rerun. Lock order: sub.mu, then Engine.mu.
	mu      sync.Mutex
	closed  bool
	result  value
	version int
	// Guarded by Engine.mu.
	reads *Reads
}

// value is a result as the page has it: a list's items, each as JSON, or
// one JSON value.
type value struct {
	list  bool
	items []string
	whole string
}

// Engine is the live functions of one database.
type Engine struct {
	reader *sql.DB // read-only, for EXPLAIN
	conn   *sql.Conn
	emit   func(Update)
	call   Call

	mu      sync.Mutex
	subs    map[key]*sub
	clients map[string]time.Time
	pending map[string]bool
	wake    chan struct{}
	// The keys Changed named since the last rerun for them.
	pendingKeys map[string]bool
	keyWake     chan struct{}
	stop        chan struct{}
	running     sync.WaitGroup
}

// current is the running engine, which the connection hooks and Changed
// report to. Nil means no engine, such as in a Go test, and they do
// nothing.
var current atomic.Pointer[Engine]

func init() {
	sqlite.RegisterConnectionHook(func(c sqlite.ExecQuerierContext, _ string) error {
		hooks, ok := c.(sqlite.HookRegisterer)
		if !ok {
			return nil
		}
		var mu sync.Mutex
		dirty := map[string]bool{}
		hooks.RegisterPreUpdateHook(func(d sqlite.SQLitePreUpdateData) {
			if current.Load() == nil || d.DatabaseName != "main" {
				return
			}
			mu.Lock()
			dirty[d.TableName] = true
			mu.Unlock()
		})
		hooks.RegisterCommitHook(func() int32 {
			mu.Lock()
			tables := dirty
			dirty = map[string]bool{}
			mu.Unlock()
			if e := current.Load(); e != nil && len(tables) > 0 {
				e.changed(tables)
			}
			return 0 // let the commit proceed
		})
		hooks.RegisterRollbackHook(func() {
			mu.Lock()
			clear(dirty)
			mu.Unlock()
		})
		return nil
	})
}

// Start starts watching the database at path. call calls a live function;
// emit sends an update to its page.
func Start(path string, call Call, emit func(Update)) (*Engine, error) {
	reader, err := sql.Open("sqlite", path+"?_pragma=query_only(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	conn, err := reader.Conn(context.Background())
	if err != nil {
		reader.Close()
		return nil, err
	}
	e := &Engine{
		reader:      reader,
		conn:        conn,
		emit:        emit,
		call:        call,
		subs:        map[key]*sub{},
		clients:     map[string]time.Time{},
		pending:     map[string]bool{},
		wake:        make(chan struct{}, 1),
		pendingKeys: map[string]bool{},
		keyWake:     make(chan struct{}, 1),
		stop:        make(chan struct{}),
	}
	current.Store(e)
	e.running.Add(3)
	go e.loop()
	go e.keyLoop()
	go e.sweep()
	return e, nil
}

// Close stops the engine. The app's engine runs until the app exits; tests
// start and stop their own.
func (e *Engine) Close() error {
	current.CompareAndSwap(e, nil)
	close(e.stop)
	e.running.Wait()
	e.conn.Close()
	return e.reader.Close()
}

// changed is called from a commit hook, on the committing connection's
// goroutine, so it only records and signals.
func (e *Engine) changed(tables map[string]bool) {
	e.mu.Lock()
	for t := range tables {
		e.pending[t] = true
	}
	e.mu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Changed calls again every live function that named one of keys with
// Watch. It only records the keys: a burst of changes calls each function
// again once, at most every keyGap.
func Changed(keys ...string) {
	e := current.Load()
	if e == nil || len(keys) == 0 {
		return
	}
	e.mu.Lock()
	for _, k := range keys {
		e.pendingKeys[k] = true
	}
	e.mu.Unlock()
	select {
	case e.keyWake <- struct{}{}:
	default:
	}
}

// keyGap is the least time between two reruns for changed keys.
const keyGap = 100 * time.Millisecond

func (e *Engine) keyLoop() {
	defer e.running.Done()
	for {
		select {
		case <-e.keyWake:
		case <-e.stop:
			return
		}
		e.mu.Lock()
		keys := e.pendingKeys
		e.pendingKeys = map[string]bool{}
		var due []*sub
		for _, s := range e.subs {
			if s.reads.watches(keys) {
				due = append(due, s)
			}
		}
		e.mu.Unlock()
		for _, s := range due {
			e.rerun(s)
		}
		select {
		case <-time.After(keyGap):
		case <-e.stop:
			return
		}
	}
}

func (e *Engine) dataVersion() int64 {
	var v int64
	if err := e.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&v); err != nil {
		log.Printf("desktop: live functions: %v", err)
	}
	return v
}

func (e *Engine) loop() {
	defer e.running.Done()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	last := e.dataVersion()
	for {
		woke := false
		select {
		case <-e.wake:
			woke = true
		case <-ticker.C:
		case <-e.stop:
			return
		}
		v := e.dataVersion()
		for waited := time.Duration(0); woke && v == last && waited < settleMax; waited += settleStep {
			time.Sleep(settleStep)
			v = e.dataVersion()
		}
		if v == last {
			continue
		}
		last = v
		e.mu.Lock()
		tables := e.pending
		e.pending = map[string]bool{}
		e.mu.Unlock()
		// No tables means the change came from somewhere the hooks cannot
		// see: another process, or a schema change. Call everything again.
		e.refresh(tables, len(tables) == 0)
	}
}

func (e *Engine) refresh(tables map[string]bool, everything bool) {
	e.mu.Lock()
	var due []*sub
	for _, s := range e.subs {
		if everything || s.reads.reads(tables) {
			due = append(due, s)
		}
	}
	e.mu.Unlock()
	for _, s := range due {
		e.rerun(s)
	}
}

// run calls s's function, and records what it read.
func (e *Engine) run(s *sub) (value, error) {
	r := newReads()
	ctx := context.WithValue(context.Background(), readsKey{}, r)
	v, err := e.call(ctx, s.method, s.args)
	e.mu.Lock()
	s.reads = r
	e.mu.Unlock()
	if err != nil {
		return value{}, err
	}
	return encode(v)
}

func (e *Engine) rerun(s *sub) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	next, err := e.run(s)
	if err != nil {
		// The last good result stays as it is, and later updates are
		// relative to it.
		s.version++
		e.emit(Update{Client: s.key.client, ID: s.key.id, Version: s.version, Error: err.Error()})
		return
	}
	u, changed := delta(s.result, next)
	if !changed {
		return
	}
	s.result = next
	s.version++
	u.Client, u.ID, u.Version = s.key.client, s.key.id, s.version
	e.emit(u)
}

// Subscribe starts watching a live function for a client and returns its
// first result. Watching again with the same id replaces the watch.
func (e *Engine) Subscribe(client, id string, method uint32, args []json.RawMessage) (Snapshot, error) {
	s := &sub{key: key{client, id}, method: method, args: args, reads: newReads()}
	// Locked before it is visible, so no rerun can start ahead of the first
	// result.
	s.mu.Lock()
	defer s.mu.Unlock()
	e.mu.Lock()
	e.clients[client] = time.Now()
	if old := e.subs[s.key]; old != nil {
		s.version = old.version
		defer e.close(old)
	}
	e.subs[s.key] = s
	e.mu.Unlock()
	v, err := e.run(s)
	if err != nil {
		s.closed = true
		e.mu.Lock()
		if e.subs[s.key] == s {
			delete(e.subs, s.key)
		}
		e.mu.Unlock()
		return Snapshot{}, err
	}
	s.result = v
	s.version++
	return Snapshot{Version: s.version, Value: v.json()}, nil
}

// Unsubscribe ends a watch. Ending one that does not exist does nothing.
func (e *Engine) Unsubscribe(client, id string) {
	e.mu.Lock()
	s := e.subs[key{client, id}]
	delete(e.subs, key{client, id})
	e.mu.Unlock()
	if s != nil {
		e.close(s)
	}
}

func (e *Engine) close(s *sub) {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

// Keep records that a client is still there. It returns false if the client
// was already dropped, so the page knows to watch again.
func (e *Engine) Keep(client string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.clients[client]; !ok {
		return false
	}
	e.clients[client] = time.Now()
	return true
}

func (e *Engine) sweep() {
	defer e.running.Done()
	ticker := time.NewTicker(clientTTL / 4)
	defer ticker.Stop()
	for {
		select {
		case <-e.stop:
			return
		case now := <-ticker.C:
			e.mu.Lock()
			var gone []*sub
			for client, seen := range e.clients {
				if now.Sub(seen) < clientTTL {
					continue
				}
				delete(e.clients, client)
				for k, s := range e.subs {
					if k.client == client {
						delete(e.subs, k)
						gone = append(gone, s)
					}
				}
			}
			e.mu.Unlock()
			for _, s := range gone {
				e.close(s)
			}
		}
	}
}

// encode turns a result into what the page gets: a list's items, or the
// whole value. A nil list is an empty one.
func encode(v any) (value, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return value{}, err
	}
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '[' {
		if isNilSlice(v) {
			return value{list: true, items: []string{}}, nil
		}
		return value{whole: string(b)}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return value{}, err
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = string(it)
	}
	return value{list: true, items: out}, nil
}

func (v value) json() json.RawMessage {
	if !v.list {
		return json.RawMessage(v.whole)
	}
	var b bytes.Buffer
	b.WriteByte('[')
	for i, it := range v.items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(it)
	}
	b.WriteByte(']')
	return b.Bytes()
}

// delta is what changed from old to next, as one update.
func delta(old, next value) (Update, bool) {
	if old.list && next.list {
		start, del, ins, changed := diff(old.items, next.items)
		return Update{List: true, Start: start, Delete: del, Items: raw(ins)}, changed
	}
	if !old.list && !next.list && old.whole == next.whole {
		return Update{}, false
	}
	return Update{Value: next.json()}, true
}

// diff finds the one splice that turns old into new: the items between the
// longest common prefix and the longest common suffix. An append, an insert,
// a delete, or an edit of one item is exactly that item. Changes far apart
// send everything between them, which is still correct.
func diff(old, new []string) (start, del int, ins []string, changed bool) {
	for start < len(old) && start < len(new) && old[start] == new[start] {
		start++
	}
	oldEnd, newEnd := len(old), len(new)
	for oldEnd > start && newEnd > start && old[oldEnd-1] == new[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if oldEnd == start && newEnd == start {
		return 0, 0, nil, false
	}
	return start, oldEnd - start, new[start:newEnd], true
}

func raw(items []string) []json.RawMessage {
	out := make([]json.RawMessage, len(items))
	for i, r := range items {
		out[i] = json.RawMessage(r)
	}
	return out
}
