package builtin

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	hci "github.com/michaelckearney/monorepo/projects/harness/internal/ci"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// ci is the built-in CI. It runs the same harness ci steps GitHub's
// workflow runs, on this machine, one run at a time:
//
//	a commit on a PR's branch   test the projects it changes, or all of
//	                            them when it changes anything else
//	a commit on main            test every project, then release each one
//	                            that changed
//
// A run starts when the control plane first asks for a commit's CI, and
// when a merge moves main. Each run has the environment image, built here
// from the commit's Dockerfile, and never pushed.
func (p *Platform) SetArtifacts(store platform.Artifacts) { p.ci.artifacts = store }

type ci struct {
	artifacts platform.Artifacts
	p         *Platform
	source    string
	image     string
	enabled   bool
	queue     sync.Mutex
	closed    bool
	// steps runs a run's steps: harness ci's, unless a test says otherwise.
	steps func(ctx context.Context, sha, ref string, out io.Writer) error

	mu   sync.Mutex
	logs map[int64]*bytes.Buffer // the runs going now, by id
	turn sync.Mutex              // one run at a time
	ctx  context.Context
	end  context.CancelFunc
	wg   sync.WaitGroup
}

// Run is one CI run.
type Run struct {
	ID          int64  `json:"id"`
	SHA         string `json:"sha"`
	Ref         string `json:"ref"`   // main, or "" for a PR's commit
	State       string `json:"state"` // pending, running, success, failure
	Description string `json:"description"`
	Started     string `json:"started"`
	Finished    string `json:"finished"`
	Subject     string `json:"subject"`
}

// stop prevents new runs from entering the queue and waits for the rest.
func (c *ci) stop() {
	c.queue.Lock()
	c.closed = true
	if c.end != nil {
		c.end()
	}
	c.queue.Unlock()
	c.wg.Wait()
}

func scanRun(sc interface{ Scan(...any) error }) (Run, error) {
	var r Run
	err := sc.Scan(&r.ID, &r.SHA, &r.Ref, &r.State, &r.Description, &r.Started, &r.Finished)
	return r, err
}

const runCols = "id, sha, ref, state, description, started, finished"

// latest is the newest run on a commit.
func (c *ci) latest(sha string) (Run, bool) {
	r, err := scanRun(c.p.db.QueryRow("SELECT "+runCols+" FROM runs WHERE sha = ? ORDER BY id DESC LIMIT 1", sha))
	return r, err == nil
}

// start queues a run on a commit, unless one is queued or going.
func (c *ci) start(sha, ref string) {
	c.queue.Lock()
	defer c.queue.Unlock()
	if !c.enabled || c.closed {
		return
	}
	if c.ctx == nil {
		c.ctx, c.end = context.WithCancel(context.Background())
		c.mu.Lock()
		c.logs = make(map[int64]*bytes.Buffer)
		c.mu.Unlock()
	}
	ctx := c.ctx
	if r, ok := c.latest(sha); ok && (r.State == "pending" || r.State == "running") {
		return
	}
	res, err := c.p.db.Exec("INSERT INTO runs (sha, ref, state, started) VALUES (?, ?, 'pending', ?)", sha, ref, stamp())
	if err != nil {
		return
	}
	id, _ := res.LastInsertId()
	c.p.touch()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.turn.Lock()
		defer c.turn.Unlock()
		if ctx.Err() != nil {
			return
		}
		c.run(ctx, id, sha, ref)
	}()
}

// run runs one run, and records how it went.
func (c *ci) run(ctx context.Context, id int64, sha, ref string) {
	var log bytes.Buffer
	c.mu.Lock()
	c.logs[id] = &log
	c.mu.Unlock()
	c.p.db.Exec("UPDATE runs SET state = 'running' WHERE id = ?", id)
	c.p.touch()
	w := &lockedWriter{mu: &c.mu, w: &log, changed: c.p.touch}
	steps := c.steps
	if steps == nil {
		steps = c.harnessCI
	}
	err := steps(context.WithValue(ctx, runID{}, id), sha, ref, w)
	state, desc := "success", ""
	if err != nil {
		fmt.Fprintf(w, "\n%v\n", err)
		state, desc = "failure", tailLines(w.String(), 20)
	}
	if ctx.Err() != nil {
		// The server stopped part way through: the run starts again when
		// it is next asked for.
		c.p.db.Exec("DELETE FROM runs WHERE id = ?", id)
	} else {
		c.p.db.Exec("UPDATE runs SET state = ?, description = ?, log = ?, finished = ? WHERE id = ?", state, desc, w.String(), stamp(), id)
	}
	c.mu.Lock()
	delete(c.logs, id)
	c.mu.Unlock()
	c.p.touch()
}

type runID struct{}

// harnessCI checks out the commit and runs harness ci's steps on it.
func (c *ci) harnessCI(ctx context.Context, sha, ref string, out io.Writer) error {
	if exec.Command("docker", "version").Run() != nil {
		return errors.New("CI needs Docker, which isn't running on this computer. Install or start Docker, then CI runs again on the next push")
	}
	root, err := os.MkdirTemp(filepath.Join(c.p.dir, "ci"), "run-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	for _, args := range [][]string{
		{"clone", "--quiet", "--no-hardlinks", "--no-checkout", c.source, root},
		{"-C", root, "checkout", "--quiet", "--detach", sha},
	} {
		if _, err := gitIn(ctx, c.p.dir, nil, args...); err != nil {
			return err
		}
	}
	df, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil {
		df = workspace.DefaultDockerfile
	}
	image := c.image + ":" + workspace.Tag(df)
	if err := hci.BuildImage(ctx, image, df, out); err != nil {
		return err
	}
	cache := filepath.Join(c.p.dir, "ci", "cache")
	base := "origin/main"
	if ref == "main" {
		base = ""
	}
	projects, err := hci.Projects(root, base)
	if err != nil {
		return err
	}
	if len(projects) == 0 {
		fmt.Fprintln(out, "no projects to test")
	}
	var failed []string
	for _, name := range projects {
		fmt.Fprintf(out, "== %s: test\n", name)
		err := hci.Test(ctx, root, image, cache, name, out)
		if c.artifacts != nil && name != "./framework" {
			run := fmt.Sprintf("run-%d-attempt-1", ctx.Value(runID{}))
			if upload := hci.Upload(ctx, c.artifacts, root, sha, run, name); upload != nil {
				err = errors.Join(err, upload)
			}
			if err == nil && base != "" {
				b, baseErr := gitIn(ctx, root, nil, "merge-base", base, sha)
				if baseErr != nil {
					return baseErr
				}
				commit := strings.TrimSpace(b)
				existing, baseErr := c.artifacts.Run(ctx, commit, name)
				if baseErr != nil {
					return baseErr
				}
				if len(existing) == 0 {
					err = hci.CaptureBase(ctx, c.artifacts, root, commit, run, image, cache, name, out)
				}
			}
		}
		if err != nil {
			fmt.Fprintln(out, err)
			failed = append(failed, name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("the tests of %s failed", strings.Join(failed, ", "))
	}
	if ref != "main" {
		return nil
	}
	fmt.Fprintln(out, "== release")
	return hci.Release(ctx, root, image, cache, publisher{c.p}, out)
}

// Runs are the newest CI runs, up to n.
func (p *Platform) Runs(ctx context.Context, n int) ([]Run, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT "+runCols+" FROM runs ORDER BY id DESC LIMIT ?", n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	for i := range out {
		s, _ := p.git(ctx, "log", "-1", "--format=%s", out[i].SHA)
		out[i].Subject = strings.TrimSpace(s)
	}
	return out, nil
}

// RunLog is what a run printed: so far, while it goes.
func (p *Platform) RunLog(ctx context.Context, id int64) (string, error) {
	p.ci.mu.Lock()
	b := p.ci.logs[id]
	var live string
	if b != nil {
		live = b.String()
	}
	p.ci.mu.Unlock()
	if b != nil {
		return live, nil
	}
	var log string
	err := p.db.QueryRowContext(ctx, "SELECT log FROM runs WHERE id = ?", id).Scan(&log)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("there is no run %d", id)
	}
	return log, err
}

// Rerun runs CI on a run's commit again.
func (p *Platform) Rerun(ctx context.Context, id int64) error {
	var sha, ref string
	if err := p.db.QueryRowContext(ctx, "SELECT sha, ref FROM runs WHERE id = ?", id).Scan(&sha, &ref); err != nil {
		return fmt.Errorf("there is no run %d", id)
	}
	p.ci.start(sha, ref)
	return nil
}

type lockedWriter struct {
	mu      *sync.Mutex
	w       *bytes.Buffer
	changed func()
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer l.changed() // the log of a run going now is shown as it grows
	return l.w.Write(b)
}

func (l *lockedWriter) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.String()
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// publisher keeps releases on this machine: each tag in the repository,
// and its assets in releases/<tag>/.
type publisher struct{ p *Platform }

func (publisher) Env() []string { return nil }

func (pb publisher) Publish(ctx context.Context, tag, head, notes string, assets map[string]string) error {
	dir := filepath.Join(pb.p.dir, "releases", filepath.FromSlash(tag))
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var names []string
	for name, src := range assets {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
		names = append(names, name)
	}
	if _, err := pb.p.git(ctx, "update-ref", "refs/tags/"+tag, head); err != nil {
		return err
	}
	project, _, _ := strings.Cut(tag, "/")
	_, err := pb.p.db.ExecContext(ctx, "INSERT OR REPLACE INTO releases (tag, project, sha, notes, assets, time) VALUES (?, ?, ?, ?, ?, ?)",
		tag, project, head, notes, jsonOf(names), stamp())
	pb.p.touch()
	return err
}

// Release is one release.
type Release struct {
	Tag     string   `json:"tag"`
	Project string   `json:"project"`
	SHA     string   `json:"sha"`
	Notes   string   `json:"notes"`
	Assets  []string `json:"assets"`
	Time    string   `json:"time"`
}

// Releases are the releases, newest first.
func (p *Platform) Releases(ctx context.Context) ([]Release, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT tag, project, sha, notes, assets, time FROM releases ORDER BY time DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Release{}
	for rows.Next() {
		var r Release
		var assets string
		if err := rows.Scan(&r.Tag, &r.Project, &r.SHA, &r.Notes, &assets, &r.Time); err != nil {
			return nil, err
		}
		fromJSON(assets, &r.Assets)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Asset is the path of one of a release's assets on this machine.
func (p *Platform) Asset(tag, name string) (string, error) {
	if strings.Contains(name, "/") || strings.Contains(tag, "..") {
		return "", errors.New("no such asset")
	}
	f := filepath.Join(p.dir, "releases", filepath.FromSlash(tag), name)
	if _, err := os.Stat(f); err != nil {
		return "", fmt.Errorf("%s has no asset %s", tag, name)
	}
	return f, nil
}

// ConfigureCI sets the repository and image used by the built-in CI runner.
// When the Git provider is external, source is its local mirror.
func (p *Platform) ConfigureCI(source, image string, enabled bool) {
	if source != "" {
		p.ci.source = source
	}
	p.ci.image = image
	p.ci.enabled = enabled
}
