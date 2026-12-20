package server

import (
	desktop "github.com/michaelckearney/monorepo/framework"

	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// localGit is a Git platform that is a bare repository on disk.
type localGit struct {
	platform.Git
	url string
}

func (g localGit) CloneURL() string            { return g.url }
func (g localGit) AuthHeader() (string, error) { return "X-Test: 1", nil }

// race is a harness on a local repo whose item branch, item/x, is one
// empty commit past main, as createBranch leaves it.
type race struct {
	t      *testing.T
	ctx    context.Context
	s      *Server
	it     *Item
	remote string
}

func newRace(t *testing.T) *race {
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote.git")
	work := filepath.Join(dir, "work")
	run(t, dir, "git", "init", "--quiet", "--bare", "-b", "main", remote)
	run(t, dir, "git", "clone", "--quiet", remote, work)
	write(t, work, "README.md", "hello\n")
	run(t, work, "git", "add", "-A")
	run(t, work, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	run(t, work, "git", "push", "--quiet", "origin", "HEAD:main")
	storage := filepath.Join(dir, "storage")
	os.MkdirAll(storage, 0o755)
	db := &store{db: desktop.TestDB(t), changed: func() {}}
	s := &Server{host: &config.Host{Storage: storage}, git: localGit{url: remote}, db: db, wake: make(chan struct{}, 1)}
	ctx := context.Background()
	if err := s.mirror(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.createBranch(ctx, "item/x", "x"); err != nil {
		t.Fatal(err)
	}
	it := &Item{Issue: 1, PR: 2, Branch: "item/x", State: "open"}
	s.items = []*Item{it}
	return &race{t: t, ctx: ctx, s: s, it: it, remote: remote}
}

// moveMain commits a new file to main on the remote.
func (r *race) moveMain(name string) {
	work := filepath.Join(r.t.TempDir(), "main")
	run(r.t, "", "git", "clone", "--quiet", "-b", "main", r.remote, work)
	write(r.t, work, name, name+"\n")
	run(r.t, work, "git", "add", "-A")
	run(r.t, work, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "main: "+name)
	run(r.t, work, "git", "push", "--quiet", "origin", "HEAD:main")
	if err := r.s.fetch(r.ctx); err != nil {
		r.t.Fatal(err)
	}
}

// session is an implementer session's clone of the item's branch.
func (r *race) session() *Session {
	dir, err := r.s.clone(r.ctx, "s1", r.it.Branch)
	if err != nil {
		r.t.Fatal(err)
	}
	return &Session{Clone: dir, Task: &Task{Bot: "implementer", Item: r.it}, Did: map[string]bool{}}
}

// branchHas is whether the remote's item branch has path.
func (r *race) branchHas(path string) bool {
	return exec.Command("git", "-C", r.remote, "cat-file", "-e", "refs/heads/item/x:"+path).Run() == nil
}

func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCommitAfterMainMergedIn is #91's race: main is merged into the branch
// while the implementer works, and its commit is still pushed.
func TestCommitAfterMainMergedIn(t *testing.T) {
	r := newRace(t)
	sess := r.session()
	r.moveMain("other.txt")
	if err := r.s.mergeMain(r.ctx, r.it); err != nil {
		t.Fatal(err)
	}
	write(t, sess.Clone, "feature.txt", "feature\n")
	out, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "feat: x"}})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if out.Data != nil {
		t.Fatalf("commit reported conflicts: %s", out.Text)
	}
	if !r.branchHas("feature.txt") || !r.branchHas("other.txt") {
		t.Fatal("the branch should have both the implementer's commit and main's")
	}
}

// TestCommitMergeOfAnotherProject: merging main brings in another
// project's changes, which the commit of the merge keeps; a change of the
// bot's own to that project is still refused.
func TestCommitMergeOfAnotherProject(t *testing.T) {
	r := newRace(t)
	r.it.Projects = []string{"harness"}
	sess := r.session()
	write(t, sess.Clone, "projects/harness/a.txt", "mine\n")
	if _, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "feat: a"}}); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	r.moveMain("projects/harbor/b.txt")
	r.moveMain("projects/harness/a.txt")
	files, err := r.s.syncClone(r.ctx, sess)
	if err != nil || len(files) == 0 {
		t.Fatalf("sync should leave a conflict in a.txt: %v %v", files, err)
	}
	write(t, sess.Clone, "projects/harness/a.txt", "both\n")

	write(t, sess.Clone, "projects/harbor/b.txt", "changed\n")
	if _, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "fix: merge"}}); err == nil || !strings.Contains(err.Error(), "outside projects/harness") {
		t.Fatalf("a change to harbor should be refused, got %v", err)
	}
	write(t, sess.Clone, "projects/harbor/b.txt", "projects/harbor/b.txt\n")
	if _, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "fix: merge"}}); err != nil {
		t.Fatalf("the merge should commit: %v", err)
	}
	if !r.branchHas("projects/harbor/b.txt") {
		t.Fatal("the branch should have main's harbor change")
	}
	// What projects share, such as the framework, is outside the project too.
	write(t, sess.Clone, "framework/c.txt", "shared\n")
	if _, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "feat: c"}}); err == nil || !strings.Contains(err.Error(), "framework/c.txt is outside projects/harness") {
		t.Fatalf("a change to the framework should be refused, got %v", err)
	}
}

// An item in one project runs on the bot's agents; an item for the whole
// repo on repo_agents.
func TestScope(t *testing.T) {
	s := &Server{repo: &config.Repo{Bots: map[string]config.Bot{"implementer": {Agents: []string{"opencode"}, RepoAgents: []string{"claude-code"}}}}}
	project := &Task{Bot: "implementer", Item: &Item{Projects: []string{"sample"}}}
	repo := &Task{Bot: "implementer", Item: &Item{}}
	if got := s.agentsFor(project); !slices.Equal(got, []string{"opencode"}) {
		t.Fatalf("project item agents %v", got)
	}
	if got := s.agentsFor(repo); !slices.Equal(got, []string{"claude-code"}) {
		t.Fatalf("repo item agents %v", got)
	}
}

// TestSyncAfterMainMergedIn: sync, too, brings in what the branch gained.
func TestSyncAfterMainMergedIn(t *testing.T) {
	r := newRace(t)
	sess := r.session()
	r.moveMain("one.txt")
	if err := r.s.mergeMain(r.ctx, r.it); err != nil {
		t.Fatal(err)
	}
	r.moveMain("two.txt")
	files, err := r.s.syncClone(r.ctx, sess)
	if err != nil || len(files) > 0 {
		t.Fatalf("sync: %v %v", files, err)
	}
	if !r.branchHas("one.txt") || !r.branchHas("two.txt") {
		t.Fatal("the branch should have all of main")
	}
}

// TestCommitConflictWithPushed: a conflict with what the branch gained is
// left for the bot, and the next commit pushes the resolution.
func TestCommitConflictWithPushed(t *testing.T) {
	r := newRace(t)
	sess := r.session()
	r.moveMain("README.md")
	if err := r.s.mergeMain(r.ctx, r.it); err != nil {
		t.Fatal(err)
	}
	write(t, sess.Clone, "README.md", "mine\n")
	out, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "docs: mine"}})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if out.Data == nil {
		t.Fatal("commit should report the conflict in README.md")
	}
	write(t, sess.Clone, "README.md", "both\n")
	if _, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "fix: keep both"}}); err != nil {
		t.Fatalf("commit after resolving: %v", err)
	}
	got, _ := exec.Command("git", "-C", r.remote, "show", "refs/heads/item/x:README.md").Output()
	if string(got) != "both\n" {
		t.Fatalf("README.md on the branch is %q", got)
	}
}

// TestMainIn: once nothing works on the branch, main is merged in; while
// an implementer task is queued, it is left alone.
func TestMainIn(t *testing.T) {
	r := newRace(t)
	r.moveMain("other.txt")
	r.s.tasks = []*Task{{Bot: "implementer", Item: r.it, Band: "queued"}}
	r.s.mainIn(r.ctx, r.it)
	if r.branchHas("other.txt") {
		t.Fatal("main was merged in under a queued implementer")
	}
	r.s.tasks = nil
	r.s.mainIn(r.ctx, r.it)
	if !r.branchHas("other.txt") {
		t.Fatal("main should be merged in once nothing works on the branch")
	}
	if r.it.CI != "pending" {
		t.Fatalf("CI is %q, want pending", r.it.CI)
	}
}

// issuesLog is the Issues platform as far as escalate uses it.
type issuesLog struct {
	labels   map[int][]string
	comments []string
}

func (f *issuesLog) CreateIssue(context.Context, string, string, []string) (platform.Issue, error) {
	return platform.Issue{}, nil
}
func (f *issuesLog) GetIssue(_ context.Context, n int) (platform.Issue, error) {
	return platform.Issue{Number: n, Labels: f.labels[n]}, nil
}
func (f *issuesLog) CloseIssue(context.Context, int) error { return nil }
func (f *issuesLog) Comment(_ context.Context, _ int, body string) error {
	f.comments = append(f.comments, body)
	return nil
}
func (f *issuesLog) SetLabels(_ context.Context, n int, labels []string) error {
	f.labels[n] = labels
	return nil
}
func (f *issuesLog) Search(context.Context, string) ([]platform.Issue, error)  { return nil, nil }
func (f *issuesLog) Poll(context.Context, time.Time) ([]platform.Event, error) { return nil, nil }
func (f *issuesLog) ParseLink(string) (int, bool)                              { return 0, false }

// TestEscalate: an item in one project that needs a change outside it
// moves to the whole repo, once its work is committed, and its next turn
// runs on repo_agents.
func TestEscalate(t *testing.T) {
	r := newRace(t)
	issues := &issuesLog{labels: map[int][]string{1: {"project:sample", "agent:opencode"}}}
	r.s.issues = issues
	r.s.repo = &config.Repo{Bots: map[string]config.Bot{"implementer": {Agents: []string{"opencode"}, RepoAgents: []string{"claude-code"}}}}
	r.it.Projects = []string{"sample"}
	sess := r.session()
	reason := Call{Flags: map[string]string{"reason": "the list needs a component @ui does not have"}}

	write(t, sess.Clone, "projects/sample/a.txt", "mine\n")
	if _, err := r.s.escalate(r.ctx, sess, reason); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("uncommitted work should be refused, got %v", err)
	}
	if _, err := r.s.commit(r.ctx, sess, Call{Flags: map[string]string{"message": "feat: a"}}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := r.s.escalate(r.ctx, sess, reason); err != nil {
		t.Fatalf("escalate: %v", err)
	}
	if got := issues.labels[1]; !slices.Equal(got, []string{"repo", "agent:opencode"}) {
		t.Fatalf("labels %v", got)
	}
	if len(issues.comments) != 1 || !strings.Contains(issues.comments[0], "@ui does not have") {
		t.Fatalf("comments %v", issues.comments)
	}
	if len(r.it.Projects) != 0 {
		t.Fatalf("the item is still in %v", r.it.Projects)
	}
	if len(r.s.tasks) != 1 || r.s.tasks[0].Bot != "implementer" || r.s.tasks[0].Item != r.it {
		t.Fatalf("the next turn should be queued, got %v", r.s.tasks)
	}
	if got := r.s.agentsFor(r.s.tasks[0]); !slices.Equal(got, []string{"claude-code"}) {
		t.Fatalf("the next turn runs on %v", got)
	}
	if _, err := r.s.escalate(r.ctx, sess, reason); err == nil {
		t.Fatal("an item for the whole repo should not escalate")
	}
}

// attachGit is a Git platform whose uploads get a link by name.
type attachGit struct{ platform.Git }

func (attachGit) Attach(_ context.Context, name string, _ []byte) (string, error) {
	return "https://files/" + name, nil
}

// A file is attached when it is linked, or named alone on its line, as a
// video's bare link is on GitHub.
func TestAttach(t *testing.T) {
	clone := t.TempDir()
	write(t, clone, "projects/sample/.desktop/v/video.webm", "v")
	write(t, clone, "projects/sample/out/a.png", "p")
	s := &Server{git: attachGit{}}
	sess := &Session{Clone: clone}
	got, err := s.attach(context.Background(), sess, "projects/sample", "It says so now.\n\n/work/projects/sample/.desktop/v/video.webm\n\n![After](out/a.png)\n\nSee out/a.png in passing.")
	if err != nil {
		t.Fatal(err)
	}
	want := "It says so now.\n\nhttps://files/video.webm\n\n![After](https://files/a.png)\n\nSee out/a.png in passing."
	if got != want {
		t.Fatalf("got %q", got)
	}
}
