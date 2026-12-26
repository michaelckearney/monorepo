package fixture

import (
	desktop "github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/builtin"

	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestStory plays the whole story, as the page does with Next, and checks
// each step's outcome. It needs Docker: sessions and CI run in containers.
func TestStory(t *testing.T) {
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("needs docker")
	}
	f, err := Start(t.TempDir(), desktop.TestDB(t), os.Stderr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Stop()
	start := time.Now()
	err = f.Story(func(chapter, step string) {
		t.Logf("%6s  %s: %s", time.Since(start).Round(time.Second), chapter, step)
	})
	if err != nil {
		s, _ := f.state()
		b, _ := json.MarshalIndent(s.Tasks, "", "  ")
		var log strings.Builder
		for _, e := range f.world.since(0) {
			log.WriteString(e.Time + " " + e.Site + " " + e.Actor + ": " + e.Text + "\n")
		}
		t.Fatalf("%v\n\nthe world log:\n%s\nthe harness's tasks:\n%s", err, log.String(), b)
	}
	readme, _ := f.git("show", "main:README.md")
	for _, want := range []string{"Hello, and welcome!", "## Contributing", "## Usage", "Its one project, hello", "## Security", "Where is the code?"} {
		if !strings.Contains(readme, want) {
			t.Errorf("main's README lacks %q:\n%s", want, readme)
		}
	}
	if greet, _ := f.git("show", "main:projects/hello/greet.go"); !strings.Contains(greet, `"Hi, "`) {
		t.Errorf("main's greet.go does not say Hi:\n%s", greet)
	}

	// Each merge runs main's CI, which releases hello: every run passes.
	p, err := builtin.Open(filepath.Join(f.dir, "host", "platform"), "sample")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	for deadline := time.Now().Add(5 * time.Minute); ; time.Sleep(2 * time.Second) {
		runs, err := p.Runs(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		going, failed := false, []string{}
		for _, r := range runs {
			if r.Ref != "main" {
				continue
			}
			switch r.State {
			case "pending", "running":
				going = true
			case "failure":
				log, _ := p.RunLog(ctx, r.ID)
				failed = append(failed, r.Subject+":\n"+log)
			}
		}
		if len(failed) > 0 {
			t.Fatalf("main's CI failed on:\n%s", strings.Join(failed, "\n\n"))
		}
		if !going {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("main's CI was still running after 5 minutes")
		}
	}
	if releases, err := p.Releases(ctx); err != nil || len(releases) == 0 {
		t.Errorf("nothing was released (%v)", err)
	}
}

// The saved history is available before any live bot session starts.
func TestSeedHistory(t *testing.T) {
	p, err := builtin.Open(t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	db := desktop.TestDB(t)
	if err := seedHistory(t.Context(), db, p); err != nil {
		t.Fatal(err)
	}
	var issue, days, sessions int
	err = db.QueryRow(`SELECT items.issue, count(DISTINCT date(audit.time)), count(sessions.id)
		FROM items JOIN audit ON audit.item = items.issue
		LEFT JOIN sessions ON sessions.id = audit.session GROUP BY items.issue`).Scan(&issue, &days, &sessions)
	if err != nil || days != 2 || sessions != 3 {
		t.Fatalf("history has %d days and %d sessions: %v", days, sessions, err)
	}
	if got, err := p.GetIssue(t.Context(), issue); err != nil || got.State != "closed" {
		t.Fatalf("expected a closed issue for the sample history, got %v (%v)", got, err)
	}
}
