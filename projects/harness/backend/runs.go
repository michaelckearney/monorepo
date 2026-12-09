package backend

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// Running a branch on your computer. The page asks the harness for a plan
// (RunPlan), then asks the desktop app it is shown in for runBranch, which
// runs here, on the computer in front of you: it gets the branch's code
// from the harness, then runs the project's run command in it, which may
// use docker with the environment image. The run ends when the command
// exits, or when you stop it. runState and stopRun follow and stop a run.

func init() {
	desktop.AddFeature("runBranch", runBranch)
	desktop.AddFeature("runState", func(_ context.Context, _ desktop.Shell, args json.RawMessage) (any, error) {
		var a struct{ ID string }
		json.Unmarshal(args, &a)
		return runs.state(a.ID), nil
	})
	desktop.AddFeature("stopRun", func(_ context.Context, _ desktop.Shell, args json.RawMessage) (any, error) {
		var a struct{ ID string }
		json.Unmarshal(args, &a)
		runs.stop(a.ID)
		return nil, nil
	})
	desktop.AtQuit(runs.stopAll)
}

// Run is a branch running on your computer, as the page shows it.
type Run struct {
	ID      string `json:"id"`
	Branch  string `json:"branch"`
	Project string `json:"project"`
	Mode    string `json:"mode"`
	// Now is what it is doing: getting the branch, in the container, or
	// on this computer.
	Now    string `json:"now"`
	Output string `json:"output"`
	Done   bool   `json:"done"`
	Result string `json:"result"` // running, ok, stopped, or what went wrong
}

type run struct {
	mu      sync.Mutex
	r       Run
	out     bytes.Buffer
	key     string
	stopped bool
	stopFns []func()
}

func (r *run) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out.Write(p)
	// Keep the last of it: a build says a lot.
	if r.out.Len() > 400_000 {
		b := r.out.Bytes()
		r.out = *bytes.NewBuffer(append([]byte(nil), b[len(b)-200_000:]...))
	}
	return len(p), nil
}

func (r *run) logf(format string, args ...any) {
	fmt.Fprintf(r, "harness: "+format+"\n", args...)
}

func (r *run) now(what string) {
	r.mu.Lock()
	r.r.Now = what
	r.mu.Unlock()
	r.logf("%s", what)
}

// onStop adds what stopping the run undoes. It reports false, having done
// nothing, once the run is stopped.
func (r *run) onStop(f func()) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return false
	}
	r.stopFns = append(r.stopFns, f)
	return true
}

func (r *run) stop() {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.stopped = true
	fns := r.stopFns
	r.mu.Unlock()
	for i := len(fns) - 1; i >= 0; i-- {
		fns[i]()
	}
}

func (r *run) finish(err error) {
	r.mu.Lock()
	stopped := r.stopped
	r.mu.Unlock()
	r.stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.r.Done, r.r.Now = true, ""
	switch {
	case stopped:
		r.r.Result = "stopped"
	case err != nil:
		r.r.Result = err.Error()
	default:
		r.r.Result = "ok"
	}
	fmt.Fprintf(&r.out, "harness: %s\n", r.r.Result)
}

// runList is the runs this app started: one at a time for each branch of
// each project, so a new run of it stops the last.
type runList struct {
	mu   sync.Mutex
	runs map[string]*run
	seq  int
}

var runs = &runList{runs: map[string]*run{}}

func (l *runList) add(plan api.RunPlan) *run {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := plan.Project + "\x00" + plan.Branch
	for _, r := range l.runs {
		if r.key == key {
			go r.stop()
		}
	}
	l.seq++
	r := &run{key: key, r: Run{ID: fmt.Sprintf("run-%d-%d", os.Getpid(), l.seq), Branch: plan.Branch, Project: plan.Project, Mode: plan.Mode, Result: "running"}}
	l.runs[r.r.ID] = r
	return r
}

func (l *runList) state(id string) Run {
	l.mu.Lock()
	r := l.runs[id]
	l.mu.Unlock()
	if r == nil {
		return Run{ID: id, Done: true, Result: "this run is not in this app: it may have quit since"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.r
	out.Output = r.out.String()
	return out
}

func (l *runList) stop(id string) {
	l.mu.Lock()
	r := l.runs[id]
	l.mu.Unlock()
	if r != nil {
		r.stop()
	}
}

func (l *runList) stopAll() {
	l.mu.Lock()
	all := make([]*run, 0, len(l.runs))
	for _, r := range l.runs {
		all = append(all, r)
	}
	l.mu.Unlock()
	for _, r := range all {
		r.stop()
	}
}

// runBranch asks you, then starts the plan the page got from RunPlan.
func runBranch(ctx context.Context, sh desktop.Shell, args json.RawMessage) (any, error) {
	var a struct{ Plan api.RunPlan }
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	p := a.Plan
	if p.Branch == "" || p.Project == "" || p.Command == "" || p.Source == "" {
		return nil, errors.New("the run's plan is missing parts: ask the harness for it again")
	}
	msg := fmt.Sprintf("This runs %s's run command, as %s has it, on this computer:\n\n%s", p.Project, p.Branch, p.Command)
	if !sh.Confirm(fmt.Sprintf("Run %s from %s, in %s?", p.Project, p.Branch, p.Mode), msg, "Run") {
		return nil, errors.New("cancelled")
	}
	r := runs.add(p)
	go func() { r.finish(execute(r, sh, p)) }()
	return runs.state(r.r.ID), nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// execute runs a plan to its end.
func execute(r *run, sh desktop.Shell, p api.RunPlan) error {
	dir := filepath.Join(desktop.DataDir(), "runs", slug(p.Project+"-"+p.Branch))
	src, data := filepath.Join(dir, "src"), filepath.Join(dir, "data")
	for _, d := range []string{src, data} {
		if err := os.RemoveAll(d); err != nil {
			return err
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	r.now(fmt.Sprintf("getting %s at %.7s from the harness", p.Branch, p.SHA))
	resp, err := sh.Get("/desktop/files/" + p.Source)
	if err != nil {
		return fmt.Errorf("getting the branch: %w", err)
	}
	err = untar(resp.Body, src)
	resp.Body.Close()
	if err != nil {
		return fmt.Errorf("unpacking the branch: %w", err)
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	path := hostPath()

	r.now("running " + p.Project + "'s run command")
	fmt.Fprintf(r, "$ %s\n", p.Command)
	cmd := shell(p.Command)
	cmd.Dir = filepath.Join(src, "projects", p.Project)
	cmd.Env = append(os.Environ(), "PATH="+path,
		"HARNESS_MODE="+p.Mode, "HARNESS_OS="+runtime.GOOS, "HARNESS_ARCH="+runtime.GOARCH,
		"HARNESS_SRC="+src, "HARNESS_IMAGE="+image(r, path, p), "HARNESS_DATA="+data,
		fmt.Sprintf("HARNESS_PORT=%d", port), "HARNESS_VERSION="+p.Version,
		fmt.Sprintf("HARNESS_RUN=%s · %s", p.Branch, p.Mode))
	cmd.Stdout, cmd.Stderr = r, r
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	var stopped atomic.Bool
	r.onStop(func() {
		stopped.Store(true)
		// Everything the command started, docker run included, which
		// passes it on to its container.
		signalGroup(cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			signalGroup(cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	err = cmd.Wait()
	close(exited)
	if err != nil && !stopped.Load() {
		return fmt.Errorf("the run command: %v", err)
	}
	return nil
}

// image is the environment image for HARNESS_IMAGE: the branch's, or main's
// while the branch's is not built yet.
func image(r *run, path string, p api.RunPlan) string {
	if p.Image == "" || p.Image == p.MainImage || p.MainImage == "" {
		return p.Image
	}
	docker := lookPath("docker", path)
	if docker == "" {
		return p.Image
	}
	if exec.Command(docker, "image", "inspect", p.Image).Run() == nil || exec.Command(docker, "pull", "-q", p.Image).Run() == nil {
		return p.Image
	}
	r.logf("%s is not built yet, so HARNESS_IMAGE is main's, %s", p.Image, p.MainImage)
	return p.MainImage
}

func shell(command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd", "/C", command)
	}
	return exec.Command("/bin/sh", "-c", command)
}

// hostPath is the run command's PATH: the places programs such as docker
// are installed, which an app started from the Dock or Finder is not told,
// then its own.
func hostPath() string {
	dirs := toolDirs()
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	return strings.Join(dirs, string(os.PathListSeparator))
}

func toolDirs() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".docker", "bin"), "/Applications/Docker.app/Contents/Resources/bin"}
	case "linux":
		return []string{"/usr/local/bin", "/usr/bin", filepath.Join(home, ".local", "bin")}
	}
	return nil
}

// lookPath finds a program in path, as the run command will.
func lookPath(name, path string) string {
	for _, d := range filepath.SplitList(path) {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// untar unpacks a tar of the repo, as git archive makes it, into dir.
func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if name == "." || strings.HasPrefix(name, ".."+string(filepath.Separator)) || filepath.IsAbs(name) || name == ".." {
			continue
		}
		path := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			target := filepath.Join(filepath.Dir(path), h.Linkname)
			if rel, err := filepath.Rel(dir, target); err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			os.MkdirAll(filepath.Dir(path), 0o755)
			if err := os.Symlink(h.Linkname, path); err != nil {
				return err
			}
		}
	}
}
