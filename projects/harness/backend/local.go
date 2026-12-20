package backend

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// local is the harness on this computer, which the desktop app runs while
// you are on "This computer": on the built-in platform, kept in the app's
// data folder. It starts once its repository is there; until then, the
// app asks you for one.
type local struct {
	dir string

	mu  sync.Mutex
	run *server.Running
	// err is why it is not running, when it tried.
	err string
}

func newLocal(dir string) *local {
	l := &local{dir: dir}
	if _, err := os.Stat(filepath.Join(dir, "harness.yaml")); err == nil {
		l.start()
	}
	return l
}

func (l *local) server() *server.Server {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.run == nil {
		return nil
	}
	return l.run.Server
}

// start starts the harness, from the harness.yaml setup wrote.
func (l *local) start() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.run != nil {
		return nil
	}
	// The page's Setup and State change with it.
	defer desktop.Changed(server.StateKey)
	r, err := server.Start(context.Background(), l.dir, desktop.DB(), server.Options{
		Changed:   desktop.Changed,
		Authorize: desktop.Authorized,
		Prepare: func(ctx context.Context, s *server.Server) error {
			if err := installWorker(ctx, s); err != nil {
				// The desktop is still useful when agent sessions cannot run.
				log.Printf("harness: %v", err)
			}
			return nil
		},
	})
	if err != nil {
		l.err = err.Error()
		if errors.Is(err, server.ErrNoRepo) {
			l.err = ""
		}
		return err
	}
	l.run, l.err = r, ""
	return nil
}

func (l *local) stop() {
	l.mu.Lock()
	r := l.run
	l.run = nil
	l.mu.Unlock()
	if r != nil {
		r.Stop()
	}
}

// Setup is the harness on this computer before its first start: whether
// it has its repository, and why it did not start, if it tried.
type Setup struct {
	Local   bool   `json:"local"`
	Ready   bool   `json:"ready"`
	Problem string `json:"problem"`
}

func (l *local) setup() Setup {
	l.mu.Lock()
	defer l.mu.Unlock()
	return Setup{Local: true, Ready: l.run != nil, Problem: l.err}
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// create makes the repository, new or brought in from source, then starts
// the harness on it.
func (l *local) create(ctx context.Context, name, source string) error {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".git")
	source = strings.TrimSpace(source)
	if name == "" && source != "" {
		name = strings.TrimSuffix(filepath.Base(strings.TrimRight(source, "/")), ".git")
	}
	if !nameRe.MatchString(name) {
		return fmt.Errorf("name it with letters, digits, dots, dashes and underscores, such as my-project")
	}
	l.mu.Lock()
	running := l.run != nil
	l.mu.Unlock()
	if running {
		return errors.New("the harness on this computer already has its repository")
	}
	if err := os.MkdirAll(filepath.Join(l.dir, "secrets"), 0o700); err != nil {
		return err
	}
	host := fmt.Sprintf(`# Written by the Harness app: the harness on this computer, on its
# built-in platform. Name a third party's platform for a part, as a
# harness on a server does, to use it instead.
repo: %s
secrets:
  claude_code_oauth_token: cat %q
# What you do on the built-in platform is on this computer, so the harness
# hears of it at once.
poll: 2s
port: 0
`, name, filepath.Join(l.dir, "secrets", "claude_code_oauth_token"))
	if err := os.WriteFile(filepath.Join(l.dir, "harness.yaml"), []byte(host), 0o644); err != nil {
		return err
	}
	h, err := config.LoadHost(l.dir)
	if err != nil {
		return err
	}
	p, err := server.OpenBuiltin(h)
	if err != nil {
		return err
	}
	if source == "" {
		err = p.Create(ctx, map[string][]byte{
			"README.md": []byte("# " + name + "\n"),
			"repo.yaml": config.DefaultRepo,
		})
	} else {
		err = p.Import(ctx, source)
	}
	p.Close()
	if err != nil {
		os.Remove(filepath.Join(l.dir, "harness.yaml"))
		return err
	}
	return l.start()
}

// signIn keeps an agent's credential, which the harness reads when a
// session needs it: for Claude Code, what `claude setup-token` prints.
func (l *local) signIn(agent, token string) error {
	token = strings.TrimSpace(token)
	if agent != "claude-code" {
		return fmt.Errorf("signing in to %s is not something this app does", agent)
	}
	if token == "" {
		return errors.New("paste the token claude setup-token printed")
	}
	path := filepath.Join(l.dir, "secrets", "claude_code_oauth_token")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(token+"\n"), 0o600)
}

// gitRoute serves the built-in repository to clone and push to, for
// whoever the server lets in: the route is the app's, and the harness on
// this computer may start after the app's server does.
func gitRoute(plane func() *server.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !desktop.Authorized(r) {
			http.Error(w, "this server needs its token", http.StatusUnauthorized)
			return
		}
		s := plane()
		if s == nil || s.Builtin() == nil {
			http.NotFound(w, r)
			return
		}
		s.Builtin().Serve(w, r)
	}
}
