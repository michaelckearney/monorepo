package server

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	desktop "github.com/michaelckearney/monorepo/framework"
	_ "modernc.org/sqlite"
)

// A state.db from before the harness kept its tables in the app's database
// is copied in once, and set aside.
func TestImportsTheOldStateDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`
		CREATE TABLE items (issue INTEGER PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE tasks (id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE audit (id INTEGER PRIMARY KEY AUTOINCREMENT, time TEXT NOT NULL, actor TEXT NOT NULL, platform TEXT NOT NULL,
			item INTEGER NOT NULL, text TEXT NOT NULL, link TEXT NOT NULL, session TEXT NOT NULL);
		CREATE TABLE sessions (id TEXT PRIMARY KEY, data TEXT NOT NULL);
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO items VALUES (7, '{"Issue":7}');
		INSERT INTO audit (time, actor, platform, item, text, link, session) VALUES ('t', 'you', 'issues', 7, 'opened #7', '', 's1');
		INSERT INTO sessions VALUES ('s1', '{"session":"s1"}');
		INSERT INTO meta VALUES ('k', 'v');`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	db := desktop.TestDB(t)
	if err := importOld(db, path); err != nil {
		t.Fatal(err)
	}
	st := &store{db: db, changed: func() {}}
	if st.get("k") != "v" || len(st.loadItems()) != 1 || st.session("s1") == nil || len(st.hist(7)) != 1 {
		t.Fatal("the old state.db was not copied in")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the old state.db is still where it was")
	}
	if _, err := os.Stat(path + ".imported"); err != nil {
		t.Fatal(err)
	}
	// Nothing to import the next time.
	if err := importOld(db, path); err != nil {
		t.Fatal(err)
	}
}
