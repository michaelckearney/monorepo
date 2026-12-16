package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// store is the harness's tables in the app's database (database/ has
// them): what the harness keeps that the platforms cannot. Items and the
// task queue could be rebuilt from the platforms; the audit log and the
// session records could not. Every write tells the pages showing State.
type store struct {
	db      *sql.DB
	changed func()
}

// tables are the harness's tables, in the order an import copies them.
var storeTables = []string{"items", "tasks", "audit", "sessions", "meta"}

// importOld copies a state.db from before the harness kept its tables in
// the app's database into db, if db has none of its own yet, and renames
// the file to state.db.imported, so it is only ever read once.
func importOld(db *sql.DB, path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	for _, t := range storeTables {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + t).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%s is from before the harness kept its data in the app's database, and the database already has the harness's data; move one aside", path)
		}
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "ATTACH DATABASE ? AS old", path); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "DETACH DATABASE old")
	tx, err := conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range storeTables {
		if _, err := tx.Exec("INSERT INTO main." + t + " SELECT * FROM old." + t); err != nil {
			return fmt.Errorf("importing %s from %s: %w", t, path, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	conn.ExecContext(context.Background(), "DETACH DATABASE old")
	return os.Rename(path, path+".imported")
}

// ItemKey is what Item depends on for item n: the page showing its issue
// and pull request watches it with desktop.Watch.
func ItemKey(n int) string { return fmt.Sprintf("item:%d", n) }

// Reset deletes everything the harness keeps in db, for a harness that
// starts over, as the fixture's does on every start.
func Reset(db *sql.DB) error {
	for _, t := range storeTables {
		if _, err := db.Exec("DELETE FROM " + t); err != nil {
			return err
		}
	}
	return nil
}

func (st *store) saveItem(it *Item) {
	b, _ := json.Marshal(it)
	st.must(st.db.Exec("INSERT INTO items (issue, data) VALUES (?, ?) ON CONFLICT (issue) DO UPDATE SET data = excluded.data", it.Issue, string(b)))
}

func (st *store) loadItems() []*Item {
	rows, err := st.db.Query("SELECT data FROM items ORDER BY issue")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*Item
	for rows.Next() {
		var raw string
		rows.Scan(&raw)
		it := &Item{}
		if json.Unmarshal([]byte(raw), it) == nil {
			out = append(out, it)
		}
	}
	return out
}

func (st *store) saveTask(t *Task) {
	b, _ := json.Marshal(t)
	st.must(st.db.Exec("INSERT INTO tasks (id, data) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET data = excluded.data", t.ID, string(b)))
}

func (st *store) deleteTask(id string) {
	st.must(st.db.Exec("DELETE FROM tasks WHERE id = ?", id))
}

func (st *store) loadTasks() []*Task {
	rows, err := st.db.Query("SELECT data FROM tasks")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*Task
	for rows.Next() {
		var raw string
		rows.Scan(&raw)
		t := &Task{}
		if json.Unmarshal([]byte(raw), t) == nil {
			out = append(out, t)
		}
	}
	return out
}

// entry is one line of the audit log.
type entry struct {
	Actor    string // you, chat, impl, disc, coord, cp, ci
	Platform string // messaging, issues, git, or "" for the harness's own
	Item     int    // the item's issue, or 0
	Text     string
	Link     string
	Session  string
}

func (st *store) audit(e entry) {
	if e.Item != 0 {
		// What the platforms have of the item may have changed too.
		defer desktop.Changed(ItemKey(e.Item))
	}
	st.must(st.db.Exec("INSERT INTO audit (time, actor, platform, item, text, link, session) VALUES (?, ?, ?, ?, ?, ?, ?)",
		time.Now().Format(time.RFC3339), e.Actor, e.Platform, e.Item, e.Text, e.Link, e.Session))
}

// clock is an audit time as the app shows it, 15:04.
func clock(t string) string {
	if at, err := time.Parse(time.RFC3339, t); err == nil {
		return at.Local().Format("15:04")
	}
	return t
}

// timeline is what happened to an item on the platforms, oldest first:
// pushes, CI, reviews, merges and closes. Comments and the opening are
// left out; the platform has those.
func (st *store) timeline(item int) []api.Event {
	rows, err := st.db.Query(`SELECT time, actor, text, link FROM audit WHERE item = ? AND platform IN ('git', 'issues')
		AND text NOT LIKE 'commented:%' AND text NOT LIKE 'opened #%' ORDER BY id`, item)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []api.Event
	for rows.Next() {
		var e api.Event
		rows.Scan(&e.Time, &e.Actor, &e.Text, &e.Link)
		if at, err := time.Parse(time.RFC3339, e.Time); err == nil {
			e.Time = at.UTC().Format(time.RFC3339)
		}
		out = append(out, e)
	}
	return out
}

// hist is an item's history, oldest first, with each session's record: what
// happened to it, and before it, the messages in the thread that led to it.
// A comment or message is Said, with its words as they were written.
func (st *store) hist(it *Item) []api.Hist {
	thread := ""
	if it.Thread != nil {
		thread = it.Thread.Link
	}
	rows, err := st.db.Query(`SELECT time, actor, item, text, session FROM audit
		WHERE item = ? OR (? != '' AND item = 0 AND platform = 'messaging' AND link = ?
			AND id < (SELECT MIN(id) FROM audit WHERE item = ?))
		ORDER BY id`, it.Issue, thread, thread, it.Issue)
	if err != nil {
		return nil
	}
	var out []api.Hist
	var sessions []string
	for rows.Next() {
		var h api.Hist
		var item int
		var sess string
		rows.Scan(&h.Time, &h.Actor, &item, &h.Text, &sess)
		if text, ok := strings.CutPrefix(h.Text, "commented: "); ok {
			h.Text, h.Said = text, true
		}
		if item == 0 {
			h.Said = true
		}
		out = append(out, h)
		sessions = append(sessions, sess)
	}
	rows.Close()
	for i, id := range sessions {
		if id != "" {
			out[i].Detail = st.session(id)
		}
	}
	return out
}

// feed is a platform's last n events, oldest first.
func (st *store) feed(platform string, n int) []api.Feed {
	rows, err := st.db.Query("SELECT id, time, actor, text, link FROM (SELECT * FROM audit WHERE platform = ? ORDER BY id DESC LIMIT ?) ORDER BY id", platform, n)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []api.Feed{}
	for rows.Next() {
		var f api.Feed
		rows.Scan(&f.ID, &f.Time, &f.Actor, &f.Text, &f.Link)
		f.Time = clock(f.Time)
		out = append(out, f)
	}
	return out
}

func (st *store) saveSession(d *api.Detail) {
	b, _ := json.Marshal(d)
	st.must(st.db.Exec("INSERT INTO sessions (id, data) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET data = excluded.data", d.Session, string(b)))
}

func (st *store) session(id string) *api.Detail {
	var raw string
	if st.db.QueryRow("SELECT data FROM sessions WHERE id = ?", id).Scan(&raw) != nil {
		return nil
	}
	d := &api.Detail{}
	json.Unmarshal([]byte(raw), d)
	return d
}

func (st *store) get(key string) string {
	var v string
	st.db.QueryRow("SELECT value FROM meta WHERE key = ?", key).Scan(&v)
	return v
}

func (st *store) set(key, value string) {
	st.must(st.db.Exec("INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value))
}

// must logs a failed write, since the harness keeps running on what it has
// in memory, and tells the pages showing State.
func (st *store) must(_ sql.Result, err error) {
	if err != nil {
		log.Printf("the harness's database: %v", err)
	}
	st.changed()
}

// doneSessions are the last n finished chat, discovery and coordinator
// sessions, newest first, as done rows. An item's sessions are in its own
// history instead.
func (st *store) doneSessions(n int) []api.Task {
	rows, err := st.db.Query("SELECT id, time, actor, text, session FROM audit WHERE item = 0 AND session != '' ORDER BY id DESC LIMIT ?", n)
	if err != nil {
		return nil
	}
	type row struct {
		id                         int
		time, actor, text, session string
	}
	var rs []row
	for rows.Next() {
		var r row
		rows.Scan(&r.id, &r.time, &r.actor, &r.text, &r.session)
		rs = append(rs, r)
	}
	rows.Close()
	var out []api.Task
	for _, r := range rs {
		d := st.session(r.session)
		if d == nil {
			continue
		}
		k := map[string]string{"chat": "chat", "discovery": "disc", "coordinator": "coord"}[d.Bot]
		out = append(out, api.Task{ID: r.session, Kind: k, Band: "done", Title: d.Label, Now: d.Result, Agent: d.Agent, Seq: r.id,
			Hist: []api.Hist{{Time: r.time, Actor: r.actor, Text: r.text, Detail: d}}})
	}
	return out
}
