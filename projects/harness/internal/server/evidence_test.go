package server

import (
	"context"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
)

type evidenceGit struct {
	platform.Git
	head string
	body string
}

func (g *evidenceGit) GetPR(context.Context, int) (platform.PR, error) {
	return platform.PR{Head: g.head, State: "open"}, nil
}
func (g *evidenceGit) UpdatePR(_ context.Context, _ int, title, body string) error {
	g.body = body
	return nil
}

type greenCI struct{}

func (greenCI) Status(context.Context, string) (platform.CI, error) {
	return platform.CI{State: "success"}, nil
}

func TestVisibleReviewWaitsForMatchingEvidence(t *testing.T) {
	r := newRace(t)
	sess := r.session()
	head := r.s.rev(r.ctx, "refs/heads/"+r.it.Branch)
	git := &evidenceGit{Git: r.s.git, head: head}
	r.s.git = git
	r.s.ci = greenCI{}
	r.s.sharedIssues = true
	r.s.repo = &config.Repo{}
	_, err := r.s.done(r.ctx, sess, Call{Flags: map[string]string{"title": "feat: show completed tasks", "summary": "All done", "visible": "yes"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.it.Done || r.it.Requested || r.it.EvidenceFor != head || len(r.s.tasks) != 1 {
		t.Fatalf("wrong review state %+v", r.it)
	}
	sess.Checkout.Head = head
	git.head = "newer"
	if _, err := r.s.evidence(r.ctx, sess, Call{Args: []string{"sample/prod/TestItems:one-left..all-done"}}); err == nil || !strings.Contains(err.Error(), "changed since CI") {
		t.Fatal(err)
	}
	if r.it.Done || r.it.Requested {
		t.Fatal("stale footage passed the review gate")
	}
}

func TestConversationGrants(t *testing.T) {
	r := newRace(t)
	s := r.s
	s.artifacts = artifacts.Disk{Root: t.TempDir()}
	s.git = hostGit{}
	first := &Session{Task: &Task{Thread: &Thread{TS: "8"}}, Clone: t.TempDir()}
	if err := s.prepareFiles(r.ctx, first, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer first.view.Close()
	path := s.localizeAt(r.ctx, first, shot, "discord/thread-8/message-42")
	if !strings.HasPrefix(path, mountPath) {
		t.Fatal(path)
	}
	for _, id := range []string{"8", "9"} {
		sess := &Session{Task: &Task{Thread: &Thread{TS: id}}, Clone: t.TempDir()}
		if err := s.prepareFiles(r.ctx, sess, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		defer sess.view.Close()
		_, err := s.readFile(r.ctx, sess, strings.TrimPrefix(path, "/work/"))
		if (err == nil) != (id == "8") {
			t.Fatalf("thread %s: %v", id, err)
		}
	}
}
