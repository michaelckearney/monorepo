// Package fixture is the harness's dev-mode world: the built-in platform,
// with a sample monorepo, a fake model provider and a mock agent. It runs
// the real harness on them, in this process, from a folder with a
// harness.yaml, as harness start would; CI is the built-in platform's own.
// Its one page plays the story, a chain of scenarios, step by step,
// beside the world log of what you and the provider did. The app's pages
// show the platform.
//
// It exists only in dev builds and tests, never in prod. Every start resets
// it to the seed data.
package fixture

import (
	"context"
	"database/sql"
	"embed"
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
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/builtin"
	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// providerKey is the fake provider's made-up key. The harness gets it from
// a secret command in harness.yaml, as it would from a secret manager.
const providerKey = "fixture-provider-key"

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
	// Server is where the harness serves its own routes, as containers
	// reach it.
	Server string

	dir      string
	db       *sql.DB
	logs     io.Writer
	srv      *http.Server
	world    *world
	provider *provider
	player   *player

	mu         sync.Mutex
	harness    *server.Server
	stop       context.CancelFunc
	http       *http.Server
	done       chan struct{}
	firstStart string
}

// Start resets dir and starts everything in it. The harness's output goes
// to logs, line by line.
func Start(dir string, db *sql.DB, logs io.Writer) (*Fixture, error) {
	os.RemoveAll(dir)
	// The story starts over each time, in the database too.
	if err := server.Reset(db); err != nil {
		return nil, err
	}
	for _, d := range []string{"host/agents/harness", "host/agents/mock"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	agent.EnableMock()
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

	// The sample, as the built-in repository's first commit.
	files := map[string][]byte{}
	fs.WalkDir(seed, "testdata/sample", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files[strings.TrimSuffix(strings.TrimPrefix(p, "testdata/sample/"), ".seed")], _ = seed.ReadFile(p)
		}
		return nil
	})
	storage := filepath.Join(dir, "host")
	p, err := builtin.Open(filepath.Join(storage, "platform"), "sample")
	if err != nil {
		return nil, err
	}
	err = p.Create(context.Background(), files)
	p.Close()
	if err != nil {
		return nil, err
	}

	w := &world{}
	f := &Fixture{URL: base, Server: server, dir: dir, db: db, logs: logs, world: w, provider: &provider{world: w, left: 80}}
	f.player = &player{f: f, status: "ready"}
	mux := http.NewServeMux()
	f.provider.routes(mux)
	f.pageRoutes(mux)
	f.srv = &http.Server{Handler: mux}
	go f.srv.Serve(ln)

	if err := build(dir); err != nil {
		f.srv.Close()
		return nil, err
	}
	host := fmt.Sprintf(`# Written by the fixture: the dev harness, on the built-in platform.
repo: sample
agents:
  mock: { api: %[1]s/provider }
secrets:
  mock_key: echo %[2]s
containers: docker
poll: 1s
port: %[3]d
`, base, providerKey, harnessPort)
	if err := os.WriteFile(filepath.Join(dir, "host", "harness.yaml"), []byte(host), 0o644); err != nil {
		return nil, err
	}
	if err := f.startHarness(); err != nil {
		f.srv.Close()
		return nil, err
	}
	f.firstStart = f.Harness().State().Started
	w.add("harness", "harness", "harness start: serving sample", nil, "")
	log.Printf("fixture: %s, harness on %s", base, server)
	return f, nil
}

// startHarness starts the harness in the host folder, as harness start
// would, serving its own routes on its port.
func (f *Fixture) startHarness() error {
	ctx, stop := context.WithCancel(context.Background())
	h, err := server.New(ctx, filepath.Join(f.dir, "host"), f.db)
	if err != nil {
		stop()
		return err
	}
	lns, err := h.Listen()
	if err != nil {
		stop()
		return err
	}
	mux := http.NewServeMux()
	h.Routes(mux)
	hs := &http.Server{Handler: mux}
	for _, ln := range lns {
		go hs.Serve(ln)
	}
	done := make(chan struct{})
	go func() {
		h.Run(ctx)
		close(done)
	}()
	f.mu.Lock()
	f.harness, f.stop, f.http, f.done = h, stop, hs, done
	f.mu.Unlock()
	return nil
}

// stopHarness stops the harness the way a host would, and waits for it.
func (f *Fixture) stopHarness() {
	f.mu.Lock()
	stop, hs, done := f.stop, f.http, f.done
	f.stop = nil
	f.mu.Unlock()
	if stop == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hs.Shutdown(ctx)
	stop()
	<-done
}

// Harness is the harness the fixture runs, which a restart replaces.
func (f *Fixture) Harness() *server.Server {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.harness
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
	h := f.Harness()
	if h == nil {
		return api.State{}, fmt.Errorf("the harness is not running")
	}
	return h.State(), nil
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

// root is the harness project's folder: the fixture runs only where the
// harness is built from source.
func root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

// build makes, for the containers, the harness client and the mock agent,
// for Linux on this machine's architecture.
func build(dir string) error {
	for _, b := range []struct {
		out, pkg string
	}{
		{filepath.Join(dir, "host", "agents", "harness", "harness"), "./cli"},
		{filepath.Join(dir, "host", "agents", "mock", "dev", "agent"), "./fixture/mockagent"},
	} {
		cmd := exec.Command("go", "build", "-o", b.out, b.pkg)
		cmd.Dir = root()
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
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
