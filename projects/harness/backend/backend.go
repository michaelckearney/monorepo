// Package backend is the desktop app's Go half. It calls the harness's
// REST API, and runs a project's branch on your computer. The app calls
// the harness at the address you give it, which it keeps. A dev build
// starts the fixture first, which runs the real harness against a fake
// world, and calls that harness.
package backend

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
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
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
)

// Services lists what the frontend can call, each an import from "@backend".
func Services() []desktop.Service {
	h := &Harness{client: &http.Client{Timeout: 10 * time.Second}, runs: map[string]*run{}}
	if desktop.Mode() == "dev" {
		f, err := fixture.Start(filepath.Join(desktop.DataDir(), "fixture"), os.Stderr)
		if err != nil {
			log.Fatalf("the fixture: %v", err)
		}
		h.fixture, h.server = f, f.Server
	} else if b, err := os.ReadFile(h.addressFile()); err == nil {
		h.server = strings.TrimSpace(string(b))
	}
	return []desktop.Service{desktop.NewService(h)}
}

// Harness is one harness server, through its REST API.
type Harness struct {
	fixture *fixture.Fixture
	client  *http.Client

	mu     sync.Mutex
	server string
	runs   map[string]*run
}

func (h *Harness) addressFile() string { return filepath.Join(desktop.DataDir(), "address") }

func (h *Harness) url(path string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.server == "" {
		return "", fmt.Errorf("no harness address yet")
	}
	return h.server + path, nil
}

// Address is the harness the app calls, such as https://my-host.example;
// empty until you give one.
func (h *Harness) Address() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.server
}

// SetAddress makes the app call the harness at address from now on, once
// it answers there.
func (h *Harness) SetAddress(address string) error {
	if h.fixture != nil {
		return fmt.Errorf("the dev build calls the fixture's harness")
	}
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%q is not an address, such as https://my-host.example", address)
	}
	resp, err := h.client.Get(address + "/api/state")
	if err != nil {
		return fmt.Errorf("nothing answers at %s: %v", address, err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s answered %s, not as a harness", address, resp.Status)
	}
	if err := os.WriteFile(h.addressFile(), []byte(address+"\n"), 0o644); err != nil {
		return err
	}
	h.mu.Lock()
	h.server = address
	h.mu.Unlock()
	return nil
}

// State is everything the harness is doing.
func (h *Harness) State() (api.State, error) {
	var s api.State
	u, err := h.url("/api/state")
	if err != nil {
		return s, err
	}
	resp, err := h.client.Get(u)
	if err != nil {
		return s, fmt.Errorf("the harness at %s does not answer", h.Address())
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return s, fmt.Errorf("the harness answered %s", resp.Status)
	}
	return s, json.NewDecoder(resp.Body).Decode(&s)
}

// Item is a work item's issue and pull request, as the platforms have them
// now.
func (h *Harness) Item(n int) (api.Item, error) {
	var it api.Item
	u, err := h.url(fmt.Sprintf("/api/items/%d", n))
	if err != nil {
		return it, err
	}
	resp, err := h.client.Get(u)
	if err != nil {
		return it, fmt.Errorf("the harness at %s does not answer", h.Address())
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		return it, fmt.Errorf("%s", strings.TrimSpace(string(b)))
	}
	return it, json.NewDecoder(resp.Body).Decode(&it)
}

// Asset is a file the Git platform hosts, such as an image in an issue,
// as a data: URL the page can show, read through the harness, which holds
// the platform's token. It is empty for a link the platform does not host,
// which the page loads from where it is.
func (h *Harness) Asset(link string) (string, error) {
	u, err := h.url("/api/asset?link=" + url.QueryEscape(link))
	if err != nil {
		return "", err
	}
	resp, err := h.client.Get(u)
	if err != nil {
		return "", fmt.Errorf("the harness at %s does not answer", h.Address())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(b)))
	}
	ct := resp.Header.Get("Content-Type")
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
