package server

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/github"
)

func TestHostedGitWithBuiltinIssuesAndCI(t *testing.T) {
	r := newRace(t)
	dir := r.s.host.Storage
	if err := os.WriteFile(filepath.Join(dir, "harness.yaml"), []byte(`repo: company/code
git: {platform: github}
issues: {platform: builtin}
ci: {platform: builtin}
image: registry.example.com/team/environment
`), 0o600); err != nil {
		t.Fatal(err)
	}
	host, err := config.LoadHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{host: host}
	defer s.closeBuiltin()
	if err := s.configurePlatforms(); err != nil {
		t.Fatal(err)
	}
	if g, ok := s.git.(*github.Client); !ok || g.Repo != "company/code" || s.sharedIssues || host.Image != "registry.example.com/team/environment" {
		t.Fatalf("wrong provider wiring: %T, %+v", s.git, host)
	}
	issue, err := s.issues.CreateIssue(r.ctx, "Tracked locally", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.issueReference(issue.Number, issue.URL); got != issue.URL {
		t.Fatalf("cross-provider issue reference = %q, want %q", got, issue.URL)
	}

	sha := r.s.rev(r.ctx, "refs/heads/main")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ran := make(chan string, 1)
	s.builtin.SetCI(func(_ context.Context, sha, ref string, _ io.Writer) error {
		ran <- sha + " " + ref
		return nil
	})
	if status, err := s.ci.Status(ctx, sha); err != nil || status.State != "pending" {
		t.Fatalf("CI for hosted commit = %+v, %v", status, err)
	}
	select {
	case got := <-ran:
		if got != sha+" main" {
			t.Fatalf("built-in CI got %q, want hosted main %s", got, sha)
		}
	case <-ctx.Done():
		t.Fatal("built-in CI did not run for the hosted commit")
	}
}
