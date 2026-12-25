package server

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	desktop "github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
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
	if st.get("k") != "v" || len(st.loadItems()) != 1 || st.session("s1") == nil {
		t.Fatal("the old state.db was not copied in")
	}
	if hist := st.hist(&Item{Issue: 7}); len(hist) != 1 || hist[0].Detail == nil || hist[0].Detail.Session != "s1" {
		t.Fatalf("expected the imported session in item history, got %+v", hist)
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

func TestHist(t *testing.T) {
	st := &store{db: desktop.TestDB(t), changed: func() {}}
	thread := "https://chat/t/1"
	// The thread that led to the item, then another thread, then the item.
	st.audit(entry{Actor: "you", Platform: "messaging", Text: "commented: Add **dates**", Link: thread})
	st.audit(entry{Actor: "chat", Platform: "messaging", Text: "On it.\n\nI'll open an item.", Link: thread})
	st.audit(entry{Actor: "you", Platform: "messaging", Text: "something else", Link: "https://chat/t/2"})
	st.audit(entry{Actor: "chat", Platform: "issues", Item: 7, Text: "opened #7 Dates, from your ask"})
	st.audit(entry{Actor: "impl", Platform: "issues", Item: 7, Text: "commented: Done.\n\n- one\n- two"})
	st.audit(entry{Actor: "ci", Platform: "git", Item: 7, Text: "CI passed on #8"})
	// Later in the same thread, after the item opened: not what led to it.
	st.audit(entry{Actor: "you", Platform: "messaging", Text: "thanks", Link: thread})

	got := st.hist(&Item{Issue: 7, Thread: &Thread{Link: thread}})
	type h struct {
		actor, text string
		said        bool
	}
	want := []h{
		{"you", "commented: Add **dates**", true},
		{"chat", "On it.\n\nI'll open an item.", true},
		{"chat", "opened #7 Dates, from your ask", false},
		{"impl", "Done.\n\n- one\n- two", true},
		{"ci", "CI passed on #8", false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if g := (h{got[i].Actor, got[i].Text, got[i].Said}); g != w {
			t.Errorf("entry %d is %+v, want %+v", i, g, w)
		}
		if got[i].Time == "" || got[i].Time[4] != '-' {
			t.Errorf("entry %d's time is %q, want a date and time", i, got[i].Time)
		}
	}

	// An item from discovery has no thread.
	if got := st.hist(&Item{Issue: 7}); len(got) != 3 {
		t.Errorf("without a thread, got %d entries, want 3", len(got))
	}
}

func TestPRCommentHistoryWhenIssueNumberMatches(t *testing.T) {
	linked := &Item{Issue: 7, PR: 42, State: "open"}
	other := &Item{Issue: 42, PR: 53, State: "open"}
	s := &Server{
		host:  &config.Host{Repo: "owner/project"},
		items: []*Item{other, linked},
		db:    &store{db: desktop.TestDB(t), changed: func() {}},
	}

	const words = "Please check this.\n\n**Thanks**"
	s.handle(platform.Event{Kind: platform.PRCommented, Number: 42, User: "owner", Text: words})

	if got := s.db.hist(linked); len(got) != 1 || !got[0].Said || got[0].Actor != "you" || got[0].Text != words {
		t.Fatalf("expected the owner's full PR comment on issue #7, got %+v", got)
	}
	if got := s.db.hist(other); len(got) != 0 {
		t.Fatalf("PR #42 comment leaked into issue #42 history: %+v", got)
	}
	if got := s.db.feed("git", 1); len(got) != 1 || got[0].Text != "commented: "+words {
		t.Fatalf("expected the comment in the git feed, got %+v", got)
	}
}

func TestDeliveredReplyHistory(t *testing.T) {
	it := &Item{Issue: 7, State: "open"}
	s := &Server{issues: &issuesLog{}, db: &store{db: desktop.TestDB(t), changed: func() {}}}
	task := &Task{
		Bot: "implementer", Item: it, Answer: "Here is why.\n\n**Details**",
		Events: []platform.Event{{Kind: platform.IssueCommented, Number: it.Issue}},
	}
	if err := s.deliver(t.Context(), &Session{Task: task}); err != nil {
		t.Fatal(err)
	}
	if got := s.db.hist(it); len(got) != 1 || !got[0].Said || got[0].Actor != "impl" || got[0].Text != task.Answer {
		t.Fatalf("expected the implementer's full reply, got %+v", got)
	}
	if got := s.db.timeline(it.Issue); len(got) != 0 {
		t.Fatalf("reply duplicated as a platform event: %+v", got)
	}
}
