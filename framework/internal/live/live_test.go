package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// quiet is how long a test waits to be sure no update is coming: longer than
// the engine's tick and settle time together.
const quiet = 600 * time.Millisecond

type harness struct {
	t       *testing.T
	path    string
	db      *sql.DB
	e       *Engine
	updates chan Update
}

// The live functions the tests watch, by method ID: what an app's services
// would be.
const (
	inFolder  uint32 = iota + 1 // the notes in a folder, by its argument
	count                       // how many notes are in the inbox
	inboxView                   // the inbox view
	allNotes                    // every note's body
	broken                      // a query that fails
	weather                     // a value from outside the database, by key
)

// outside is the weather, which the database does not hold.
var outside = "sunny"

func (h *harness) call(ctx context.Context, method uint32, args []json.RawMessage) (any, error) {
	q := func(query string, args ...any) (any, error) { return Query(ctx, h.db, query, args) }
	switch method {
	case inFolder:
		var folder string
		json.Unmarshal(args[0], &folder)
		return q("SELECT id, body FROM notes WHERE folder = ? ORDER BY id", folder)
	case count:
		rows, err := q("SELECT count(*) AS n FROM notes WHERE folder = 'inbox'")
		return rows, err
	case inboxView:
		return q("SELECT * FROM inbox")
	case allNotes:
		return q("SELECT body FROM notes ORDER BY id")
	case broken:
		return q("SELECT nope FROM notes")
	case weather:
		Watch(ctx, "weather")
		return map[string]string{"weather": outside}, nil
	}
	return nil, fmt.Errorf("no method %d", method)
}

func start(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, path: filepath.Join(t.TempDir(), "app.db"), updates: make(chan Update, 100)}
	var err error
	h.db, err = sql.Open("sqlite", h.path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	h.exec(`CREATE TABLE notes (id INTEGER PRIMARY KEY, folder TEXT, body TEXT);
		CREATE INDEX notes_folder ON notes(folder);
		CREATE TABLE settings (k TEXT PRIMARY KEY, v TEXT);
		INSERT INTO notes (folder, body) VALUES ('inbox', 'one'), ('inbox', 'two'), ('archive', 'old');`)
	h.e, err = Start(h.path, h.call, func(u Update) { h.updates <- u })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.e.Close()
		h.db.Close()
	})
	return h
}

func (h *harness) exec(q string, args ...any) {
	h.t.Helper()
	if _, err := h.db.Exec(q, args...); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) next() Update {
	h.t.Helper()
	select {
	case u := <-h.updates:
		return u
	case <-time.After(3 * time.Second):
		h.t.Fatal("no update arrived")
		return Update{}
	}
}

func (h *harness) none() {
	h.t.Helper()
	select {
	case u := <-h.updates:
		h.t.Fatalf("unexpected update: %+v", u)
	case <-time.After(quiet):
	}
}

func arg(v any) []json.RawMessage {
	b, _ := json.Marshal(v)
	return []json.RawMessage{b}
}

func rowsText(rows []json.RawMessage) string {
	var parts []string
	for _, r := range rows {
		parts = append(parts, string(r))
	}
	return strings.Join(parts, " ")
}

func TestUpdatesAreSplicesOfChangedItems(t *testing.T) {
	h := start(t)
	snap, err := h.e.Subscribe("c", "1", inFolder, arg("inbox"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(snap.Value); got != `[{"id":1,"body":"one"},{"id":2,"body":"two"}]` || snap.Version != 1 {
		t.Fatalf("snapshot v%d: %s", snap.Version, got)
	}

	h.exec("INSERT INTO notes (folder, body) VALUES ('inbox', 'three')")
	u := h.next()
	if !u.List || u.Version != 2 || u.Start != 2 || u.Delete != 0 || rowsText(u.Items) != `{"id":4,"body":"three"}` {
		t.Fatalf("append: %+v %s", u, rowsText(u.Items))
	}

	h.exec("UPDATE notes SET body = 'ONE' WHERE id = 1")
	u = h.next()
	if u.Version != 3 || u.Start != 0 || u.Delete != 1 || rowsText(u.Items) != `{"id":1,"body":"ONE"}` {
		t.Fatalf("edit: %+v %s", u, rowsText(u.Items))
	}

	// In a transaction with several writes, one update.
	tx, _ := h.db.Begin()
	tx.Exec("DELETE FROM notes WHERE id = 2")
	tx.Exec("DELETE FROM notes WHERE id = 4")
	tx.Commit()
	u = h.next()
	if u.Version != 4 || u.Start != 1 || u.Delete != 2 || len(u.Items) != 0 {
		t.Fatalf("deletes: %+v", u)
	}
	h.none()
}

func TestOnlyChangesThatMatterSendAnything(t *testing.T) {
	h := start(t)
	if _, err := h.e.Subscribe("c", "1", inFolder, arg("inbox")); err != nil {
		t.Fatal(err)
	}
	h.exec("INSERT INTO settings VALUES ('theme', 'dark')") // a table it does not read
	h.exec("UPDATE notes SET body = 'older' WHERE id = 3")  // a row outside its result
	tx, _ := h.db.Begin()                                   // never committed
	tx.Exec("INSERT INTO notes (folder) VALUES ('inbox')")
	tx.Rollback()
	h.none()
}

func TestTablesAreFoundThroughJoinsAndIndexes(t *testing.T) {
	h := start(t)
	h.exec("CREATE VIEW inbox AS SELECT n.body, s.v FROM notes n JOIN settings s ON s.k = n.folder")
	// Answered from the index alone: the table itself is never opened.
	if _, err := h.e.Subscribe("c", "count", count, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.e.Subscribe("c", "view", inboxView, nil); err != nil {
		t.Fatal(err)
	}
	h.exec("INSERT INTO settings VALUES ('inbox', 'x')")
	if u := h.next(); u.ID != "view" {
		t.Fatalf("settings change reached %q", u.ID)
	}
	h.exec("INSERT INTO notes (folder, body) VALUES ('inbox', 'n')")
	got := map[string]bool{h.next().ID: true, h.next().ID: true}
	if !got["count"] || !got["view"] {
		t.Fatalf("notes change reached %v", got)
	}
}

func TestAnotherProcessWritingIsSeen(t *testing.T) {
	cli, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("no sqlite3 command")
	}
	h := start(t)
	if _, err := h.e.Subscribe("c", "1", allNotes, nil); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cli, h.path, "INSERT INTO notes (folder, body) VALUES ('x', 'from outside')").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if u := h.next(); rowsText(u.Items) != `{"body":"from outside"}` {
		t.Fatalf("outside write: %+v", u)
	}
}

func TestKeysCallAgainAndWholeValuesAreSent(t *testing.T) {
	h := start(t)
	snap, err := h.e.Subscribe("c", "w", weather, nil)
	if err != nil || string(snap.Value) != `{"weather":"sunny"}` {
		t.Fatalf("snapshot: %s %v", snap.Value, err)
	}
	outside = "rain"
	defer func() { outside = "sunny" }()
	Changed("traffic") // a key it does not watch
	h.none()
	Changed("weather")
	if u := h.next(); u.List || string(u.Value) != `{"weather":"rain"}` {
		t.Fatalf("change: %+v", u)
	}
	Changed("weather") // the same result again sends nothing
	h.none()
}

func TestErrorsAreReported(t *testing.T) {
	h := start(t)
	if _, err := h.e.Subscribe("c", "bad", broken, nil); err == nil {
		t.Fatal("want an error for a missing column")
	}
	if _, err := h.e.Subscribe("c", "none", 99, nil); err == nil {
		t.Fatal("want an error for a missing method")
	}
}

func TestClients(t *testing.T) {
	h := start(t)
	if h.e.Keep("c") {
		t.Fatal("an unknown client was kept")
	}
	h.e.Subscribe("c", "1", allNotes, nil)
	if !h.e.Keep("c") {
		t.Fatal("a watching client was not kept")
	}
	h.e.Unsubscribe("c", "1")
	h.exec("INSERT INTO notes (folder) VALUES ('inbox')")
	h.none()
}

func TestDiff(t *testing.T) {
	for _, c := range []struct {
		old, new   string
		start, del int
		ins        string
		changed    bool
	}{
		{"a b c", "a b c", 0, 0, "", false},
		{"a b", "a b c", 2, 0, "c", true},
		{"a b c", "a x c", 1, 1, "x", true},
		{"a b c", "a c", 1, 1, "", true},
		{"", "a", 0, 0, "a", true},
		{"a b c d", "x b c y", 0, 4, "x b c y", true},
		{"a a", "a a a", 2, 0, "a", true},
	} {
		start, del, ins, changed := diff(strings.Fields(c.old), strings.Fields(c.new))
		if start != c.start || del != c.del || strings.Join(ins, " ") != c.ins || changed != c.changed {
			t.Errorf("diff(%q, %q) = %d, %d, %q, %v", c.old, c.new, start, del, ins, changed)
		}
	}
}
