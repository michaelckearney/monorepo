// Package backend is the desktop app's Go half, which is also the harness
// itself: the released runtime is this app's binary. harness start runs
// the control plane and serves it, with the app, at harness.yaml's port.
// The app shows the harness it is served by, through services that read
// the control plane directly. It also runs a project's branch on your
// computer. A dev build starts the fixture, which runs the real harness
// against a fake world, in this process.
package backend

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/fixture"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/ci"
	"github.com/michaelckearney/monorepo/projects/harness/internal/client"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// started is the control plane harness start made, which it serves.
var started *server.Server

// Command runs what the binary does other than the app: harness start on a
// host, harness ci in CI, and, inside a session's container, where
// HARNESS_TOKEN is set, the client bots call. ok is false for anything
// else, which the app handles.
func Command(args []string) (code int, ok bool) {
	if tok := os.Getenv("HARNESS_TOKEN"); tok != "" {
		return client.Run(os.Getenv("HARNESS_URL"), tok, args), true
	}
	if len(args) == 0 {
		return 0, false
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "ci":
		return ci.Run(ctx, args[1:]), true
	case "start":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "usage: harness start\n\nharness start starts the server for the repo in harness.yaml, read from this folder.")
			return 2, true
		}
		if err := start(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "harness:", err)
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// start runs the harness for the harness.yaml in this folder until ctx
// ends: the control plane, and the app's server, which serves the harness's
// own routes too, at its port.
func start(ctx context.Context) error {
	dir, _ := os.Getwd()
	fmt.Fprintln(os.Stderr, "harness: runtime", desktop.Version())
	s, err := server.New(ctx, dir)
	if err != nil {
		return err
	}
	if err := s.InstallClient(); err != nil {
		return err
	}
	lns, err := s.Listen()
	if err != nil {
		return err
	}
	started = s
	ctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	err = desktop.Serve(ctx, lns...)
	stop()
	<-done
	return err
}

// Routes are the harness's own routes, which harness start serves.
func Routes(mux *http.ServeMux) {
	if started != nil {
		started.Routes(mux)
	}
}

// Services lists what the frontend can call, each an import from "@backend".
func Services() []desktop.Service {
	h := &Harness{runs: map[string]*run{}}
	switch {
	case started != nil:
		h.plane = func() *server.Server { return started }
	case desktop.Mode() == "dev":
		f, err := fixture.Start(filepath.Join(desktop.DataDir(), "fixture"), os.Stderr)
		if err != nil {
			log.Fatalf("the fixture: %v", err)
		}
		h.fixture, h.plane = f, f.Harness
	default:
		h.plane = func() *server.Server { return nil }
	}
	return []desktop.Service{desktop.NewService(h)}
}

// Harness is the harness this app is served by.
type Harness struct {
	fixture *fixture.Fixture
	plane   func() *server.Server

	mu   sync.Mutex
	runs map[string]*run
}

func (h *Harness) server() (*server.Server, error) {
	if s := h.plane(); s != nil {
		return s, nil
	}
	return nil, fmt.Errorf("no harness runs here: harness start serves the app with one")
}

// State is everything the harness is doing.
func (h *Harness) State() (api.State, error) {
	s, err := h.server()
	if err != nil {
		return api.State{}, err
	}
	return s.State(), nil
}

// Item is a work item's issue and pull request, as the platforms have them
// now.
func (h *Harness) Item(ctx context.Context, n int) (api.Item, error) {
	s, err := h.server()
	if err != nil {
		return api.Item{}, err
	}
	return s.Item(ctx, n)
}

// Asset is a file the Git platform hosts, such as an image in an issue,
// as a data: URL the page can show, read by the harness, which holds the
// platform's token. It is empty for a link the platform does not host,
// which the page loads from where it is.
func (h *Harness) Asset(ctx context.Context, link string) (string, error) {
	s, err := h.server()
	if err != nil {
		return "", err
	}
	b, ct, err := s.Asset(ctx, link)
	if errors.Is(err, platform.ErrNotOurs) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(ct, "image/") {
		return "", fmt.Errorf("%s is not an image", link)
	}
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// Fixture is the fixture's page, in a dev build; empty otherwise.
func (h *Harness) Fixture() string {
	if h.fixture == nil {
		return ""
	}
	return h.fixture.URL + "/"
}

// Run is a project's run command, running on your computer for one branch.
type Run struct {
	ID      string `json:"id"`
	Branch  string `json:"branch"`
	Project string `json:"project"`
	Mode    string `json:"mode"`
	Output  string `json:"output"`
	Done    bool   `json:"done"`
	Result  string `json:"result"` // running, ok, or what went wrong
}

type run struct {
	Run
	mu  sync.Mutex
	out bytes.Buffer
	cmd *exec.Cmd
}

func (r *run) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.out.Len() < 200_000 {
		r.out.Write(p)
	}
	return len(p), nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// RunBranch runs a project's run command for a branch on your computer, in
// a mode from the project's list, with HARNESS_MODE set to it. The branch
// is checked out in a clone of the app's own, with your credentials.
func (h *Harness) RunBranch(branch, project, mode string) (Run, error) {
	if h.fixture == nil {
		return Run{}, fmt.Errorf("running a branch needs your own sign-in to the Git platform, which only the dev build has yet")
	}
	url, auth := h.fixture.Git()
	dir := filepath.Join(desktop.DataDir(), "runs", slugRe.ReplaceAllString(strings.ToLower(branch), "-"))
	git := func(dir string, args ...string) error {
		cmd := exec.Command("git", append([]string{"-c", "http.extraHeader=" + auth}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		os.MkdirAll(filepath.Dir(dir), 0o755)
		if err := git(filepath.Dir(dir), "clone", "--quiet", url, dir); err != nil {
			return Run{}, err
		}
	}
	if err := git(dir, "fetch", "--quiet", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
		return Run{}, err
	}
	if err := git(dir, "checkout", "--quiet", "--force", "--detach", "origin/"+branch); err != nil {
		return Run{}, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "projects", project, "project.yaml"))
	if err != nil {
		return Run{}, fmt.Errorf("%s has no projects/%s/project.yaml", branch, project)
	}
	p, err := config.ParseProject(project, raw)
	if err != nil {
		return Run{}, err
	}
	if p.Run == nil {
		return Run{}, fmt.Errorf("%s has no run command", project)
	}
	if !slices.Contains(p.Run.Modes, mode) {
		return Run{}, fmt.Errorf("%s runs in %s, not %s", project, strings.Join(p.Run.Modes, ", "), mode)
	}
	r := &run{Run: Run{ID: fmt.Sprintf("run-%d", time.Now().UnixNano()), Branch: branch, Project: project, Mode: mode, Result: "running"}}
	cmd := exec.Command("/bin/sh", "-c", p.Run.Command)
	cmd.Dir = filepath.Join(dir, "projects", project)
	cmd.Env = append(os.Environ(), "HARNESS_MODE="+mode)
	cmd.Stdout, cmd.Stderr = r, r
	ownGroup(cmd)
	fmt.Fprintf(r, "$ %s   (in projects/%s, %s, HARNESS_MODE=%s)\n", p.Run.Command, project, branch, mode)
	if err := cmd.Start(); err != nil {
		return Run{}, err
	}
	r.cmd = cmd
	h.mu.Lock()
	h.runs[r.ID] = r
	h.mu.Unlock()
	go func() {
		err := cmd.Wait()
		r.mu.Lock()
		r.Done, r.Result = true, "ok"
		if err != nil {
			r.Result = err.Error()
		}
		r.mu.Unlock()
	}()
	return h.RunState(r.ID), nil
}

// RunState is a run's output so far.
func (h *Harness) RunState(id string) Run {
	h.mu.Lock()
	r := h.runs[id]
	h.mu.Unlock()
	if r == nil {
		return Run{ID: id, Done: true, Result: "no such run"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.Run
	out.Output = r.out.String()
	return out
}

// StopRun stops a run and everything it started.
func (h *Harness) StopRun(id string) {
	h.mu.Lock()
	r := h.runs[id]
	h.mu.Unlock()
	if r != nil && r.cmd != nil && r.cmd.Process != nil {
		signalGroup(r.cmd.Process.Pid, syscall.SIGTERM)
	}
}

// ServiceShutdown stops the runs, the fixture and the harness it started,
// when the app quits.
func (h *Harness) ServiceShutdown() error {
	h.mu.Lock()
	ids := make([]string, 0, len(h.runs))
	for id := range h.runs {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	for _, id := range ids {
		h.StopRun(id)
	}
	if h.fixture != nil {
		h.fixture.Stop()
	}
	return nil
}
