// Package builtin is the harness's own platform: messaging, issues, pull
// requests, git hosting and CI, kept on the harness's server, for one
// person. There are no accounts: whoever the server lets in, with its token
// or on its tailnet, is the owner, "you". The harness acts as "harness".
//
// It is the default. harness.yaml names a third-party platform for a part,
// such as GitHub for git or Discord for messaging, to use that instead.
//
// What it keeps:
//
//	platform.db         issues and PRs, comments, reviews, messages, cards,
//	                    CI runs, releases, and the events Poll hands the
//	                    control plane
//	git/<name>.git      the repository, bare
//	releases/<tag>/     each release's assets
//	ci/                 CI's checkouts and caches
package builtin

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	_ "modernc.org/sqlite"
)

// The two who act on the platform.
const (
	Owner = "you"
	Bot   = "harness"
)

// Platform is the built-in platform for one repository.
type Platform struct {
	dir  string
	name string // the repository's name, such as monorepo
	db   store
	ci   *ci
	msg  Messaging

	mu sync.Mutex
	// listen is the control plane's, once it listens: each message you
	// write, and each button you press.
	events func(platform.Event)
	press  func(owner bool, id string) string
	// changed is told whenever anything changes, for the pages that show
	// it.
	changed func()
}

const schema = `
CREATE TABLE IF NOT EXISTS issues (
	number INTEGER PRIMARY KEY,
	pr INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL, body TEXT NOT NULL, user TEXT NOT NULL,
	created TEXT NOT NULL, updated TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'open', closed TEXT NOT NULL DEFAULT '', closed_by TEXT NOT NULL DEFAULT '',
	labels TEXT NOT NULL DEFAULT '[]',
	-- A PR's: its branch, the base it merges into, and how it ended.
	head TEXT NOT NULL DEFAULT '', base TEXT NOT NULL DEFAULT '', draft INTEGER NOT NULL DEFAULT 0,
	head_sha TEXT NOT NULL DEFAULT '', merged INTEGER NOT NULL DEFAULT 0, merge_sha TEXT NOT NULL DEFAULT '',
	merged_at TEXT NOT NULL DEFAULT '', reviewers TEXT NOT NULL DEFAULT '[]');
CREATE TABLE IF NOT EXISTS comments (
	id INTEGER PRIMARY KEY AUTOINCREMENT, number INTEGER NOT NULL,
	user TEXT NOT NULL, body TEXT NOT NULL, time TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS comments_number ON comments (number);
CREATE TABLE IF NOT EXISTS reviews (
	id INTEGER PRIMARY KEY AUTOINCREMENT, number INTEGER NOT NULL,
	user TEXT NOT NULL, state TEXT NOT NULL, body TEXT NOT NULL, time TEXT NOT NULL);
-- What people did, for Poll: what the harness did itself is not here.
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT, time TEXT NOT NULL, kind TEXT NOT NULL,
	number INTEGER NOT NULL, user TEXT NOT NULL, state TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL DEFAULT '', merged INTEGER NOT NULL DEFAULT 0, labels TEXT NOT NULL DEFAULT '[]');
CREATE TABLE IF NOT EXISTS channels (name TEXT PRIMARY KEY, created TEXT NOT NULL);
-- Messages: a thread's first message has thread = '', and its replies
-- the first's id. A card is a message the harness keeps up to date.
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT, channel TEXT NOT NULL, thread TEXT NOT NULL,
	user TEXT NOT NULL, text TEXT NOT NULL, time TEXT NOT NULL,
	card TEXT NOT NULL DEFAULT '', delivered INTEGER NOT NULL DEFAULT 1);
CREATE INDEX IF NOT EXISTS messages_where ON messages (channel, thread);
CREATE TABLE IF NOT EXISTS files (
	id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, type TEXT NOT NULL, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT, sha TEXT NOT NULL, ref TEXT NOT NULL,
	state TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', log TEXT NOT NULL DEFAULT '',
	started TEXT NOT NULL, finished TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS runs_sha ON runs (sha);
CREATE TABLE IF NOT EXISTS releases (
	tag TEXT PRIMARY KEY, project TEXT NOT NULL, sha TEXT NOT NULL, notes TEXT NOT NULL,
	assets TEXT NOT NULL, time TEXT NOT NULL);
`

// Open opens the built-in platform kept in dir, for the repository name,
// making what is missing. The repository is empty until Create or Import
// fills it.
func Open(dir, name string) (*Platform, error) {
	for _, d := range []string{"git", "releases", "ci"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "platform.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("platform.db: %v", err)
	}
	p := &Platform{dir: dir, name: name}
	p.db = store{DB: db, changed: p.touch}
	p.ci = &ci{p: p, source: p.Bare(), image: p.Image(), enabled: true}
	p.msg.p = p
	for _, ch := range []string{"general"} {
		p.db.Exec("INSERT OR IGNORE INTO channels (name, created) VALUES (?, ?)", ch, stamp())
	}
	// A run the last server left unfinished starts again when asked for.
	p.db.Exec("DELETE FROM runs WHERE finished = ''")
	return p, nil
}

// SetCI replaces what CI runs on a commit, for tests: steps says whether
// the commit passes.
func (p *Platform) SetCI(steps func(ctx context.Context, sha, ref string, out io.Writer) error) {
	p.ci.steps = steps
}

// Close closes its database, once CI's runs have stopped.
func (p *Platform) Close() error {
	p.ci.stop()
	return p.db.Close()
}

// OnChange calls f whenever something changes on the platform.
func (p *Platform) OnChange(f func()) {
	p.mu.Lock()
	p.changed = f
	p.mu.Unlock()
}

func (p *Platform) touch() {
	p.mu.Lock()
	f := p.changed
	p.mu.Unlock()
	if f != nil {
		f()
	}
}

// Name is the repository's name.
func (p *Platform) Name() string { return p.name }

func stamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func parse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// event records what you did, for Poll.
func (p *Platform) event(kind string, number int, e platform.Event) {
	labels := "[]"
	if e.Labels != nil {
		labels = jsonOf(e.Labels)
	}
	p.db.Exec("INSERT INTO events (time, kind, number, user, state, text, merged, labels) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		stamp(), kind, number, Owner, e.State, e.Text, e.Merged, labels)
	p.touch()
}

// Poll is what you did since a time: comments, reviews, closes, reopens,
// and labels. CI and main the control plane reads for itself.
func (p *Platform) Poll(ctx context.Context, since time.Time) ([]platform.Event, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT id, time, kind, number, user, state, text, merged, labels FROM events ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []platform.Event
	for rows.Next() {
		var id, number int
		var at, kind, user, state, text, labels string
		var merged bool
		if err := rows.Scan(&id, &at, &kind, &number, &user, &state, &text, &merged, &labels); err != nil {
			return nil, err
		}
		if parse(at).Before(since) {
			continue
		}
		e := platform.Event{ID: fmt.Sprint("builtin-", id), Kind: kind, Number: number, User: user, State: state, Text: text, Merged: merged}
		if kind == platform.IssueLabeled {
			fromJSON(labels, &e.Labels)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// Its one connection is free again, for the links.
	for i := range out {
		out[i].Link = p.IssueLink(out[i].Number)
		if out[i].Kind == platform.IssueCommented && strings.Contains(out[i].Link, "#/repository/pulls/") {
			out[i].Kind = platform.PRCommented
		}
	}
	return out, nil
}

// The platform is the harness's issues and git; Messaging is its
// messaging, a type of its own, since both have a Search and a ParseLink.
var (
	_ platform.Issues    = (*Platform)(nil)
	_ platform.Git       = (*Platform)(nil)
	_ platform.Messaging = (*Messaging)(nil)
	_ platform.Listener  = (*Messaging)(nil)
	_ platform.Board     = (*Messaging)(nil)
)
