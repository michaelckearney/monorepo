package fixture

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// ci is the fake GitHub's CI. It runs for real: on every push to a PR's
// branch it runs each project's test command, then its build command, and
// checks the build's artifacts, in a container. It is the only test runner.
type ci struct {
	g     *gitHub
	world *world
	dir   string // checkouts and the Go cache

	mu   sync.Mutex
	runs []*ciRun
}

// ciRun is one CI run, on one commit.
type ciRun struct {
	SHA         string `json:"sha"`
	PR          int    `json:"pr"`
	State       string `json:"state"` // pending, success, failure
	Description string `json:"description"`
	Log         string `json:"log"`
	Took        string `json:"took,omitempty"`
}

// image is the session image for a commit, as the real CI makes it: built
// from the commit's Dockerfile and tagged by its contents, unless that
// image exists already. The harness finds it on the host, as it would
// after pulling it from the registry.
func (c *ci) image(rev string) (string, error) {
	df, err := c.g.git("show", rev+":Dockerfile")
	if err != nil {
		return "", err
	}
	image := "ghcr.io/" + c.g.owner + "/" + c.g.repo + ":" + workspace.Tag([]byte(df))
	if exec.Command("docker", "image", "inspect", image).Run() == nil {
		return image, nil
	}
	cmd := exec.Command("docker", "build", "-q", "-t", image, "-")
	// The classic builder uses a base image already on the host as it is;
	// BuildKit asks the registry first, so it cannot build offline.
	cmd.Env = append(os.Environ(), "DOCKER_BUILDKIT=0")
	cmd.Stdin = strings.NewReader(df)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building %s: %v: %s", image, err, out)
	}
	return image, nil
}

// ciLabel marks CI's containers, so a new fixture removes any an old one
// left behind.
const ciLabel = "harness.fixture=ci"

// start records a pending run for the commit and runs it. Called with the
// fake GitHub's lock held.
func (c *ci) start(sha string, pr int) {
	run := &ciRun{SHA: sha, PR: pr, State: "pending"}
	c.g.statuses[sha] = run
	c.mu.Lock()
	c.runs = append(c.runs, run)
	c.mu.Unlock()
	c.world.add("ci", "ci", fmt.Sprintf("started on %s for PR #%d", short(sha), pr), nil, fmt.Sprintf("gh-%d", pr))
	go c.run(run)
}

func (c *ci) run(run *ciRun) {
	start := time.Now()
	log, err := c.check(run.SHA)
	c.g.mu.Lock()
	defer c.g.mu.Unlock()
	run.Log, run.Took = log, time.Since(start).Round(100*time.Millisecond).String()
	if err != nil {
		run.State = "failure"
		run.Description = tailLines(log, 12)
	} else {
		run.State = "success"
	}
	words := map[string]string{"success": "passed", "failure": "failed"}[run.State]
	c.world.add("ci", "ci", fmt.Sprintf("%s on %s for PR #%d, in %s", words, short(run.SHA), run.PR, run.Took), log, fmt.Sprintf("gh-%d", run.PR))
}

// check checks out the commit and runs every project's test and build, in
// the commit's session image.
func (c *ci) check(sha string) (string, error) {
	src, err := os.MkdirTemp(c.dir, "src-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(src)
	archive := exec.Command("sh", "-c", fmt.Sprintf("git -C %q archive %s | tar -x -C %q", c.g.bare(), sha, src))
	if out, err := archive.CombinedOutput(); err != nil {
		return string(out), err
	}
	var script strings.Builder
	script.WriteString("set -e\n")
	dirs, _ := filepath.Glob(filepath.Join(src, "projects", "*", "project.yaml"))
	for _, path := range dirs {
		name := filepath.Base(filepath.Dir(path))
		raw, _ := os.ReadFile(path)
		p, err := config.ParseProject(name, raw)
		if err != nil {
			return err.Error(), err
		}
		dir := "/src/projects/" + name
		if p.Test != nil {
			fmt.Fprintf(&script, "echo '== %s: test'\ncd %s && %s\n", name, dir, p.Test.Command)
		}
		if p.Build != nil {
			fmt.Fprintf(&script, "echo '== %s: build'\ncd %s && %s\n", name, dir, p.Build.Command)
			for _, a := range p.Build.Artifacts {
				fmt.Fprintf(&script, "test -e %q || { echo 'artifact %s: %s is missing'; exit 1; }\necho 'artifact %s: %s'\n", a.Source, a.Target, a.Source, a.Target, a.Source)
			}
		}
	}
	if len(dirs) == 0 {
		script.WriteString("echo 'no projects'\n")
	}
	image, err := c.image(sha)
	if err != nil {
		return err.Error(), err
	}
	cache := filepath.Join(c.dir, "go-cache")
	os.MkdirAll(cache, 0o755)
	cmd := exec.Command("docker", "run", "--rm", "--label", ciLabel, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-v", src+":/src", "-v", cache+":/tmp/go-cache", "-w", "/src",
		"-e", "HOME=/tmp", "-e", "GOCACHE=/tmp/go-cache", "-e", "GOFLAGS=-mod=mod", "-e", "GOPROXY=off", "-e", "CGO_ENABLED=0",
		image, "sh", "-c", script.String())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	return out.String(), err
}

func (c *ci) recent() []*ciRun {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []*ciRun{}
	for i := len(c.runs) - 1; i >= 0 && len(out) < 12; i-- {
		r := *c.runs[i]
		out = append(out, &r)
	}
	return out
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
