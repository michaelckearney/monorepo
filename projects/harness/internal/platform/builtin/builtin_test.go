package builtin

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

func open(t *testing.T) *Platform {
	t.Helper()
	p, err := Open(t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	p.SetCI(func(context.Context, string, string, io.Writer) error { return nil })
	if err := p.Create(context.Background(), map[string][]byte{"README.md": []byte("hello\n"), "repo.yaml": []byte("version: 1\n")}); err != nil {
		t.Fatal(err)
	}
	return p
}

// push commits a change to a branch of a clone and pushes it, as the
// harness does.
func push(t *testing.T, p *Platform, branch, file, text string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		out, err := gitIn(context.Background(), dir, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	run("clone", "-q", p.CloneURL(), ".")
	if p.sha("refs/heads/"+branch) != "" {
		run("checkout", "-q", branch)
	} else {
		run("checkout", "-q", "-b", branch)
	}
	os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
	run("add", "-A")
	run("commit", "-q", "-m", "change "+file)
	run("push", "-q", "origin", "HEAD:refs/heads/"+branch)
	return run("rev-parse", "HEAD")
}

func TestIssuesAndPRs(t *testing.T) {
	ctx := context.Background()
	p := open(t)
	start := time.Now()
	is, err := p.CreateIssue(ctx, "Say hello", "Why: …", []string{"project:sample"})
	if err != nil || is.Number != 1 || is.User != Bot {
		t.Fatalf("CreateIssue: %+v, %v", is, err)
	}
	head := push(t, p, "item-1", "hello.txt", "hi\n")
	pr, err := p.OpenPR(ctx, "feat: say hello", "Closes #1", "item-1", "main", true)
	if err != nil || pr.Number != 2 || pr.Head != head || !pr.Draft {
		t.Fatalf("OpenPR: %+v, %v", pr, err)
	}
	files, err := p.Files(ctx, 2)
	if err != nil || len(files) != 1 || files[0].Path != "hello.txt" || files[0].Status != "added" || files[0].Additions != 1 {
		t.Fatalf("Files: %+v, %v", files, err)
	}

	// What you do reaches Poll; what the harness does doesn't.
	p.Comment(ctx, 1, "the harness's own comment")
	if err := p.CommentAs(ctx, 1, "please say hi"); err != nil {
		t.Fatal(err)
	}
	if err := p.Review(ctx, 2, "approved", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.SetLabels(ctx, 1, []string{"agent:mock"}); err != nil {
		t.Fatal(err)
	}
	events, err := p.Poll(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	if got := strings.Join(kinds, " "); got != "issue.commented pr.review_submitted issue.labeled" || events[1].State != "approved" || events[0].User != Owner {
		t.Fatalf("Poll: %+v", events)
	}

	// The search words the control plane uses.
	if open, _ := p.Search(ctx, "is:pr is:open"); len(open) != 1 || open[0].Number != 2 {
		t.Fatalf("open PRs: %+v", open)
	}
	sha, err := p.Merge(ctx, 2, "feat: say hello (#2)", head)
	if err != nil {
		t.Fatal(err)
	}
	if p.sha("refs/heads/main") != sha {
		t.Fatal("main is not the merge")
	}
	if msg, _ := p.git(ctx, "log", "-1", "--format=%s", "main"); strings.TrimSpace(msg) != "feat: say hello (#2)" {
		t.Fatalf("the merge's subject: %q", msg)
	}
	merged, _ := p.Search(ctx, "is:pr is:merged merged:>="+start.UTC().Format("2006-01-02T15:04:05Z"))
	if len(merged) != 1 {
		t.Fatalf("merged since: %+v", merged)
	}
	if _, err := p.Merge(ctx, 2, "again", head); err == nil {
		t.Fatal("a merged PR merged again")
	}
	// The branch goes, and its PR keeps the commit, under refs/pull.
	p.git(ctx, "update-ref", "-d", "refs/heads/item-1")
	if got, _ := p.GetPR(ctx, 2); got.Head != head || p.sha("refs/pull/2/head") != head {
		t.Fatalf("a deleted branch's PR: %+v", got)
	}
	if n, ok := p.ParseLink(p.IssueLink(2)); !ok || n != 2 {
		t.Fatalf("ParseLink(%s) = %d, %v", p.IssueLink(2), n, ok)
	}
	if data, ct, err := p.Download(ctx, p.FileURL("main", "hello.txt")); err != nil || string(data) != "hi\n" || !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Download: %q %q %v", data, ct, err)
	}
}

func TestMessaging(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := open(t)
	m := p.Messaging()
	// Written before the harness listens: it gets it once it does.
	thread, err := m.Send(ctx, "general", "", "add a hello")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan platform.Event, 4)
	go m.Listen(ctx, func(e platform.Event) { got <- e }, func(owner bool, id string) string { return "pressed " + id })
	e := <-got
	if e.Kind != platform.MessageCreated || e.Thread != thread || e.Text != "add a hello" || e.User != Owner {
		t.Fatalf("the first message: %+v", e)
	}
	if _, err := m.Post(ctx, "general", thread, "on it"); err != nil {
		t.Fatal(err)
	}
	m.Send(ctx, "general", thread, "thanks")
	if e := <-got; e.Thread != thread || e.Text != "thanks" {
		t.Fatalf("a reply: %+v", e)
	}
	hist, _ := m.History(ctx, "general", thread)
	if len(hist) != 3 || hist[1].User != Bot {
		t.Fatalf("History: %+v", hist)
	}
	ch, th, ok := m.ParseLink(m.Permalink("general", hist[2].TS))
	if !ok || ch != "general" || th != thread {
		t.Fatalf("ParseLink of a reply: %s %s %v", ch, th, ok)
	}

	// A card, then the same card again, changed.
	id, err := m.Show(ctx, "pull-requests", "", platform.Card{Title: "#2", Text: "draft", Button: &platform.Button{ID: "approve:2", Label: "Approve"},
		Files: []platform.File{{Name: "a.png", ContentType: "image/png", Data: []byte("png")}}})
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := m.Show(ctx, "pull-requests", id, platform.Card{Title: "#2", Text: "ready", Files: []platform.File{{Name: "a.png", ContentType: "image/png", Data: []byte("png")}}}); again != id {
		t.Fatalf("Show replaced %s with %s", id, again)
	}
	cards, _ := m.Channel(ctx, "pull-requests")
	if len(cards) != 1 || cards[0].Card.Text != "ready" || len(cards[0].Card.Files) != 1 {
		t.Fatalf("the card: %+v", cards)
	}
	if answer, _ := m.Press("approve:2"); answer != "pressed approve:2" {
		t.Fatalf("Press: %q", answer)
	}
	if chans, _ := m.Channels(ctx); strings.Join(chans, " ") != "general pull-requests" {
		t.Fatalf("Channels: %v", chans)
	}
}

func TestImport(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "trunk"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		if _, err := gitIn(ctx, src, nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Open(t.TempDir(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.Import(ctx, src); err != nil {
		t.Fatal(err)
	}
	if !p.Ready() {
		t.Fatal("no main after importing a repo whose branch is trunk")
	}
	if err := p.Import(ctx, src); err == nil {
		t.Fatal("imported twice")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
}
