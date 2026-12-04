// Package fixture is the harness's dev-mode world: one server with fake
// Slack and GitHub APIs (with real git and real CI behind GitHub), a fake
// model provider, a mock agent, and a sample monorepo. It starts the real
// harness against them with the harness's own CLI: harness start, in a
// folder with a harness.yaml. Its one page plays the story, a chain of
// scenarios, step by step, beside the world log of everything that happens
// outside the harness.
//
// It exists only in dev builds and tests, never in prod. Every start resets
// it to the seed data.
package fixture

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// The fixture's made-up credentials. The harness gets its own from secret
// commands in harness.yaml, as it would from a secret manager; youToken is
// yours, for the desktop app's own git.
const (
	githubToken        = "fixture-github-token"
	youToken           = "fixture-alex-token"
	slackToken         = "fixture-slack-token"
	slackSigningSecret = "fixture-signing-secret"
	providerKey        = "fixture-provider-key"
)

// seed is the sample monorepo. It lives in testdata, which the go tool
// ignores, so its Go files are not this module's; its go.mod is stored as
// go.mod.seed, because embed leaves out any folder that holds a go.mod.
//
//go:embed all:testdata/sample
var seed embed.FS

// attachments are files you attach to comments in the story.
//
//go:embed testdata/attachments
var attachments embed.FS

// Fixture is the running fake world and the harness started against it.
type Fixture struct {
	// URL is the fixture's page, and its APIs' base.
	URL string
	// Server is the harness's REST API.
	Server string

	dir      string
	logs     io.Writer
	srv      *http.Server
	world    *world
	slack    *slack
	github   *gitHub
	provider *provider
	player   *player

	mu         sync.Mutex
	harness    *exec.Cmd
	done       chan struct{}
	firstStart string
}

// Start resets dir and starts everything in it. The harness's output goes
// to logs, line by line.
func Start(dir string, logs io.Writer) (*Fixture, error) {
	stopLeftovers(dir)
	os.RemoveAll(dir)
	for _, d := range []string{"git", "host", "ci", "server/agents/harness", "server/agents/mock", "bin"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	base := fmt.Sprintf("http://%s", ln.Addr())
	harnessPort, err := freePort()
	if err != nil {
		return nil, err
	}
	server := fmt.Sprintf("http://127.0.0.1:%d", harnessPort)

	w := &world{}
	// The App's key, which the harness signs its JWTs with, as a GitHub
	// App's private key.
	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	keyFile := filepath.Join(dir, "app.pem")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(appKey)}), 0o600); err != nil {
		return nil, err
	}
	gh := &gitHub{base: base + "/github", gitRoot: filepath.Join(dir, "git"), appKey: appKey, world: w,
		owner: "alex", repo: "sample", issues: map[int]*ghIssue{}, pulls: map[int]*ghPull{}, comments: map[int][]ghComment{}, statuses: map[string]*ciRun{}, attachments: map[string][]byte{}}
	gh.ci = &ci{g: gh, world: w, dir: filepath.Join(dir, "ci")}
	files := map[string][]byte{}
	fs.WalkDir(seed, "testdata/sample", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files[strings.TrimSuffix(strings.TrimPrefix(p, "testdata/sample/"), ".seed")], _ = seed.ReadFile(p)
		}
		return nil
	})
	if err := gh.seedRepo(files); err != nil {
		return nil, err
	}
	// CI has run on main before the story starts, so main's image is there.
	if _, err := gh.ci.image("main"); err != nil {
		return nil, err
	}
	f := &Fixture{URL: base, Server: server, dir: dir, logs: logs, world: w, github: gh,
		slack:    &slack{base: base + "/slack", webhook: server + "/webhooks/slack", world: w},
		provider: &provider{world: w, left: 80}}
	f.player = &player{f: f, status: "ready"}

	mux := http.NewServeMux()
	gh.routes(mux)
	f.slack.routes(mux)
	f.provider.routes(mux)
	f.pageRoutes(mux)
	f.srv = &http.Server{Handler: mux}
	go f.srv.Serve(ln)

	if err := build(dir); err != nil {
		f.srv.Close()
		return nil, err
	}
	host := fmt.Sprintf(`# Written by the fixture: the dev harness, against the fake world.
repo: alex/sample
messaging:
  platform: slack
  api: %[1]s/slack/api
  channels: [%[2]s]
issues: { platform: github, api: %[1]s/github/api }
git:    { platform: github, api: %[1]s/github/api, remote: %[1]s/github/git }
agents:
  mock: { api: %[1]s/provider }
secrets:
  github_app_id: echo 1
  github_app_private_key: cat %[3]s
  slack_token: echo %[5]s
  slack_signing_secret: echo %[6]s
  mock_key: echo %[7]s
containers: docker
# The fake GitHub answers at once, so the story need not wait on a poll.
poll: 1s
port: %[8]d
storage: %[9]s
`, base, channel, keyFile, "", slackToken, slackSigningSecret, providerKey, harnessPort, filepath.Join(dir, "server"))
	if err := os.WriteFile(filepath.Join(dir, "host", "harness.yaml"), []byte(host), 0o644); err != nil {
		return nil, err
	}
	if err := f.startHarness(); err != nil {
		f.srv.Close()
		return nil, err
	}
	s, _ := f.state()
	f.firstStart = s.Started
	w.add("harness", "harness", "harness start: serving alex/sample", nil, "")
	log.Printf("fixture: %s, harness on %s", base, server)
	return f, nil
}

// stopLeftovers stops what a fixture that was killed left running in dir:
// its harness, and CI's containers. The harness removes its own sessions'
// containers when it starts.
func stopLeftovers(dir string) {
	if raw, err := os.ReadFile(dir + ".pid"); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			syscall.Kill(-pid, syscall.SIGTERM)
			for i := 0; i < 50 && syscall.Kill(-pid, 0) == nil; i++ {
				time.Sleep(100 * time.Millisecond)
			}
			syscall.Kill(-pid, syscall.SIGKILL)
		}
		os.Remove(dir + ".pid")
	}
	if out, err := exec.Command("docker", "ps", "-aq", "--filter", "label="+ciLabel).Output(); err == nil {
		if ids := strings.Fields(string(out)); len(ids) > 0 {
			exec.Command("docker", append([]string{"rm", "-f"}, ids...)...).Run()
		}
	}
}

// startHarness runs harness start in the host folder, in a process group of
// its own, and waits until it answers.
func (f *Fixture) startHarness() error {
	cmd := exec.Command(filepath.Join(f.dir, "bin", "harness"), "start")
	cmd.Dir = filepath.Join(f.dir, "host")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	os.WriteFile(f.dir+".pid", []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
	done := make(chan struct{})
	f.mu.Lock()
	f.harness, f.done = cmd, done
	f.mu.Unlock()
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			fmt.Fprintln(f.logs, "[harness]", sc.Text())
		}
		cmd.Wait()
		close(done)
	}()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			return fmt.Errorf("harness start exited; its output is above")
		default:
		}
		if _, err := f.state(); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("harness start did not answer within a minute")
}

// stopHarness stops the harness the way a host would: SIGTERM, then
// SIGKILL if it takes too long.
func (f *Fixture) stopHarness() {
	f.mu.Lock()
	cmd, done := f.harness, f.done
	f.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
	}
	os.Remove(f.dir + ".pid")
}

// RestartHarness stops the harness and starts it again on the same
// storage, as a host restart would.
func (f *Fixture) RestartHarness() error {
	f.world.add("harness", "fixture", "stopping the harness", nil, "")
	f.stopHarness()
	f.world.add("harness", "fixture", "starting the harness again, on the same storage", nil, "")
	return f.startHarness()
}

// Stop stops the harness and the fake world.
func (f *Fixture) Stop() {
	f.stopHarness()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	f.srv.Shutdown(ctx)
}

// Story plays the whole story, step by step, and returns at the first step
// that does not finish within its time.
func (f *Fixture) Story(each func(chapter, step string)) error {
	for _, ch := range story {
		for _, st := range ch.Steps {
			if each != nil {
				each(ch.Title, st.Title)
			}
			if err := f.play(st, 4*time.Minute); err != nil {
				return fmt.Errorf("%s: %s: %v", ch.Title, st.Title, err)
			}
		}
	}
	return nil
}

func (f *Fixture) play(st Step, d time.Duration) error {
	if st.Do != nil {
		if err := st.Do(f); err != nil {
			return err
		}
	}
	return f.waitState(d, func(s api.State) bool { return st.Done(f, s) })
}

func (f *Fixture) state() (api.State, error) {
	var s api.State
	c := http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(f.Server + "/api/state")
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return s, fmt.Errorf("the harness answered %s", resp.Status)
	}
	return s, json.NewDecoder(resp.Body).Decode(&s)
}

// waitState waits until ok holds for the harness's state.
func (f *Fixture) waitState(d time.Duration, ok func(api.State) bool) error {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if s, err := f.state(); err == nil && ok(s) {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("waited %s", d)
}

// The stories' helpers.

func (f *Fixture) item(title string) (*api.Task, error) {
	s, err := f.state()
	if err != nil {
		return nil, err
	}
	if t := item(s, title); t != nil {
		return t, nil
	}
	return nil, fmt.Errorf("no item %q", title)
}

func (f *Fixture) pr(title string) (int, error) {
	t, err := f.item(title)
	if err != nil {
		return 0, err
	}
	return t.PR, nil
}

// threadOf is the ts of the thread that a message of yours started.
func (f *Fixture) threadOf(text string) string {
	for _, t := range f.slack.threads() {
		if t.Text == text && !t.Bot {
			return t.TS
		}
	}
	return ""
}

// repliedTo is whether the harness replied in the thread of your message
// with something that has want in it.
func (f *Fixture) repliedTo(text, want string) bool {
	ts := f.threadOf(text)
	if ts == "" {
		return false
	}
	for _, r := range f.slack.replied(ts) {
		if strings.Contains(r, want) {
			return true
		}
	}
	return false
}

func (f *Fixture) ciOf(pr int) string {
	f.github.mu.Lock()
	defer f.github.mu.Unlock()
	p := f.github.pulls[pr]
	if p == nil {
		return ""
	}
	if run := f.github.statuses[f.github.sha("refs/heads/"+p.Head)]; run != nil {
		return run.State
	}
	return "pending"
}

func (f *Fixture) issueState(n int) string {
	f.github.mu.Lock()
	defer f.github.mu.Unlock()
	if i := f.github.issues[n]; i != nil {
		return i.State
	}
	return ""
}

// Git is what the desktop app needs to run a branch on your computer: the
// fake GitHub's clone URL for the repo, and your credential for it.
func (f *Fixture) Git() (url, authHeader string) {
	return f.github.base + "/git/alex/sample.git", "Authorization: Basic " + basic("x-access-token:"+youToken)
}

// root is the harness project's folder: the fixture runs only where the
// harness is built from source.
func root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

// build makes the dev harness for the host, and for the containers its
// client and the mock agent, for Linux on this machine's architecture.
func build(dir string) error {
	for _, b := range []struct {
		out, pkg string
		linux    bool
	}{
		{filepath.Join(dir, "bin", "harness"), "./cli", false},
		{filepath.Join(dir, "server", "agents", "harness", "harness"), "./cli", true},
		{filepath.Join(dir, "server", "agents", "mock", "dev", "agent"), "./fixture/mockagent", true},
	} {
		cmd := exec.Command("go", "build", "-tags", "dev", "-o", b.out, b.pkg)
		cmd.Dir = root()
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b.linux {
			cmd.Env = append(cmd.Env, "GOOS=linux", "GOARCH="+runtime.GOARCH)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("building %s: %v: %s", b.pkg, err, out)
		}
	}
	return nil
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}
