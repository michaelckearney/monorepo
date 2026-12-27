// Package backend is the desktop app's Go half, which is also the harness
// itself: the released runtime is this app's binary. harness start runs
// the control plane and serves it, with the app, at harness.yaml's port.
// The app shows the harness it is served by, through services that read
// the control plane directly. On "This computer", the app runs a harness
// of its own, on the built-in platform (local.go). On your computer, the
// desktop app also runs a project's branch, with its runBranch feature
// (runs.go). A dev build starts the fixture, which runs the real harness
// against the built-in platform and a fake model provider, in this
// process.
package backend

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/fixture"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/ci"
	"github.com/michaelckearney/monorepo/projects/harness/internal/client"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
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
	if code, ok := artifacts.MountCommand(args); ok {
		return code, true
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "ci":
		return ci.Run(ctx, args[1:]), true
	case "start":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "usage: harness start\n\nharness start starts the server for the repo in ~/.harness/server/harness.yaml, and keeps everything else in that folder.")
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

// start runs the harness for ~/.harness/server/harness.yaml until ctx
// ends: the control plane, and the app's server, which serves the harness's
// own routes too, at its port.
func start(ctx context.Context) error {
	dir, err := config.ServerDir()
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "harness: runtime", desktop.Version())
	// The app's database, with the harness's tables, is the server's, in
	// its folder.
	desktop.UseDataDir(dir)
	running, err := server.Start(ctx, dir, desktop.DB(), server.Options{
		Changed:   desktop.Changed,
		Authorize: desktop.Authorized,
		Prepare:   installWorker,
		Serve: func(ctx context.Context, s *server.Server, listeners []net.Listener) error {
			started = s
			defer func() { started = nil }()
			drainOnSignal(ctx, s)
			return desktop.Serve(ctx, listeners...)
		},
	})
	if err != nil {
		return err
	}
	return running.Wait()
}

func installWorker(ctx context.Context, s *server.Server) error {
	return s.InstallClient(ctx, desktop.Version(), desktop.Releases())
}

// Routes are the harness's own routes, which harness start serves; on
// your computer, the built-in repository's.
func Routes(mux *http.ServeMux) {
	if started != nil {
		started.Routes(mux)
		return
	}
	if h := current; h != nil {
		mux.HandleFunc("/git/", gitRoute(h.plane))
	}
}

// current is the Harness the app's server serves now.
var current *Harness

// Services lists what the frontend can call, each an import from "@backend".
func Services() []desktop.Service {
	h := &Harness{}
	switch {
	case started != nil:
		h.plane = func() *server.Server { return started }
	case desktop.Mode() == "dev":
		f, err := fixture.Start(filepath.Join(desktop.DataDir(), "fixture"), desktop.DB(), os.Stderr, desktop.Changed)
		if err != nil {
			log.Fatalf("the fixture: %v", err)
		}
		h.fixture, h.plane = f, f.Harness
	default:
		h.local = newLocal(filepath.Join(desktop.DataDir(), "harness"))
		h.plane = h.local.server
	}
	current = h
	return []desktop.Service{desktop.NewService(h)}
}

// Harness is the harness this app is served by.
type Harness struct {
	fixture *fixture.Fixture
	local   *local
	plane   func() *server.Server
}

func (h *Harness) server() (*server.Server, error) {
	if s := h.plane(); s != nil {
		return s, nil
	}
	if h.local != nil {
		return nil, errSetup
	}
	return nil, fmt.Errorf("no harness runs here: harness start serves the app with one")
}

// errSetup is the answer while the harness on this computer has no
// repository yet: the app asks for one.
var errSetup = errors.New("the harness on this computer needs a repository first")

// Setup is whether the harness on this computer is set up: Local is false
// for a harness on a server. A page watches it with useLive.
func (h *Harness) Setup(ctx context.Context) Setup {
	desktop.Watch(ctx, server.StateKey)
	if h.local == nil {
		return Setup{Ready: true}
	}
	return h.local.setup()
}

// Create makes the repository of the harness on this computer, and starts
// it: a new one, named name, when source is empty; otherwise one brought
// in from source, a folder with a git repository or an address git clones
// from, such as a GitHub URL.
func (h *Harness) Create(ctx context.Context, name, source string) error {
	if h.local == nil {
		return errors.New("this harness runs on a server; its repository is set there")
	}
	return h.local.create(ctx, name, source)
}

// SignIn keeps an agent's credential on this computer, for the harness
// here: for Claude Code, what claude setup-token prints.
func (h *Harness) SignIn(agent, token string) error {
	if h.local == nil {
		return errors.New("this harness runs on a server; its sign-ins are set there")
	}
	return h.local.signIn(agent, token)
}

// State is everything the harness is doing. A page watches it with
// useLive, and gets it again whenever it changes.
func (h *Harness) State(ctx context.Context) (api.State, error) {
	desktop.Watch(ctx, server.StateKey)
	s, err := h.server()
	if err != nil {
		return api.State{}, err
	}
	return s.State(), nil
}

// Item is a work item's issue and pull request, as the platforms have them
// now. A page watches it with useLive, and gets it again whenever the
// harness hears of a change to the item.
func (h *Harness) Item(ctx context.Context, n int) (api.Item, error) {
	desktop.Watch(ctx, server.ItemKey(n))
	s, err := h.server()
	if err != nil {
		return api.Item{}, err
	}
	return s.Item(ctx, n)
}

// Preview is the prompt the implementer would get on item n's next turn,
// with repo.yaml as it is on branch.
func (h *Harness) Preview(ctx context.Context, n int, branch string) (string, error) {
	s, err := h.server()
	if err != nil {
		return "", err
	}
	return s.Preview(ctx, n, branch)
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

// RunPlan is how the desktop app runs a branch of a project on your
// computer, in a mode, with the branch's tar offered for it to download.
// The app's runBranch feature runs it.
func (h *Harness) RunPlan(ctx context.Context, branch, project, mode string) (api.RunPlan, error) {
	s, err := h.server()
	if err != nil {
		return api.RunPlan{}, err
	}
	plan, tar, err := s.RunPlan(ctx, branch, project, mode)
	if err != nil {
		return api.RunPlan{}, err
	}
	f, err := desktop.Offer(tar, plan.SHA[:12]+".tar")
	if err != nil {
		return api.RunPlan{}, err
	}
	plan.Source = f.ID
	return plan, nil
}

// ServiceShutdown stops the fixture and the harness it started, or the
// harness on this computer, when the app quits or you switch servers.
func (h *Harness) ServiceShutdown() error {
	if h.fixture != nil {
		h.fixture.Stop()
	}
	if h.local != nil {
		h.local.stop()
	}
	return nil
}
