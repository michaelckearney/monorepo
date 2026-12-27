// Package server is what harness serve runs: the control plane, the command
// API bots call, the provider proxy, the REST API the desktop app calls,
// Slack's webhooks, and polling the platforms that send none.
package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/integrations"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/builtin"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/discord"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/github"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/slack"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// Server is one harness for one monorepo.
type Server struct {
	host         *config.Host
	msg          platform.Messaging
	issues       platform.Issues
	git          platform.Git
	ci           platform.Checks
	artifacts    platform.Artifacts
	artifactMu   sync.Mutex
	sharedIssues bool
	change       func(...string)
	authorize    func(*http.Request) bool
	// builtin is the built-in platform, when any part is on it.
	builtin *builtin.Platform
	rt      workspace.Runtime
	secret  platform.Secret
	db      *store
	port    int
	label   string // marks this harness's containers
	started string

	// gateMu lets one merge gate check run at a time, so two events for
	// one item never merge it twice.
	gateMu sync.Mutex
	// runs is the sessions running, which shutdown waits for.
	runs sync.WaitGroup

	mu       sync.Mutex
	repo     *config.Repo
	projects []api.Project
	items    []*Item
	tasks    []*Task
	sessions map[string]*Session  // by token
	usage    map[string]int       // percent left, by agent, as the proxy last saw it
	resets   map[string]time.Time // when that reading's window resets, by agent
	// ready is what sessions need that this machine has: "docker", the
	// container runtime, and each agent whose credential the harness has.
	// needs is what queued tasks wait for that it lacks, for the app to
	// ask for.
	ready map[string]bool
	needs []string
	seq   int
	wake  chan struct{}
	// draining is set when a newer runtime waits to take over: no new
	// session starts, so the running ones end and the launcher switches.
	draining bool
}

// Drain starts no new session from now on, so that once the running ones
// end, the launcher can switch to a newer runtime. Queued tasks stay
// queued, for the next runtime.
func (s *Server) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tasks {
		if t.Band == "running" {
			return false
		}
	}
	return len(s.sessions) == 0
}

func (s *Server) Drain() {
	s.mu.Lock()
	s.draining = true
	s.mu.Unlock()
	s.poke()
}

// New reads harness.yaml in dir, mirrors the repo, and loads what the last
// run left in db, the app's database. Listen and Run then serve it.
func newServer(ctx context.Context, dir string, db *sql.DB, opts Options) (_ *Server, err error) {
	h, err := config.LoadHost(dir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		host:      h,
		change:    opts.Changed,
		authorize: opts.Authorize,
		rt:        workspace.Runtime{Bin: h.Containers},
		secret:    hostSecrets(h),
		sessions:  map[string]*Session{},
		usage:     map[string]int{},
		resets:    map[string]time.Time{},
		ready:     map[string]bool{},
		wake:      make(chan struct{}, 1),
		started:   time.Now().Format(time.RFC3339),
	}
	sum := sha256.Sum256([]byte(h.Storage))
	s.label = "harness.storage=" + hex.EncodeToString(sum[:6])
	defer func() {
		if err != nil {
			s.closeBuiltin()
		}
	}()
	if err := s.configurePlatforms(); err != nil {
		return nil, err
	}

	for _, d := range []string{"clones", "agents/harness", "caches", "sessions"} {
		if err := os.MkdirAll(filepath.Join(h.Storage, d), 0o755); err != nil {
			return nil, err
		}
	}
	if err := writeGitWrapper(filepath.Join(h.Storage, "agents", "harness", "git")); err != nil {
		return nil, err
	}
	if err := importOld(db, filepath.Join(h.Storage, "state.db")); err != nil {
		return nil, err
	}
	if err := importHandoff(db, dir); err != nil {
		return nil, err
	}
	s.db = &store{db: db, changed: s.changed, notify: s.notify}
	// A harness that was killed leaves its containers and clones behind.
	s.rt.StopAll(s.label)
	if err := artifacts.Recover(ctx, s.rt, s.label, filepath.Join(h.Storage, "sessions")); err != nil {
		return nil, err
	}
	os.RemoveAll(filepath.Join(h.Storage, "clones"))
	os.MkdirAll(filepath.Join(h.Storage, "clones"), 0o755)
	s.recover()

	if err := s.mirror(ctx); err != nil {
		return nil, err
	}
	if err := s.loadRepo(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) configurePlatforms() error {
	h := s.host
	var err error
	for role, id := range map[string]string{"messaging": h.Messaging.Platform, "git": h.Git.Platform, "issues": h.Issues.Platform, "ci": h.CI.Platform, "artifacts": h.Artifacts.Platform} {
		if !integrations.Supports(id, role) {
			return fmt.Errorf("%s does not support %s", id, role)
		}
	}
	if h.Messaging.Platform == config.Builtin || h.Git.Platform == config.Builtin ||
		h.Issues.Platform == config.Builtin || h.CI.Platform == config.Builtin {
		if s.builtin, err = OpenBuiltin(h); err != nil {
			return err
		}
		if h.Git.Platform == config.Builtin && !s.builtin.Ready() {
			return ErrNoRepo
		}
	}
	s.artifacts = artifacts.Disk{Root: filepath.Join(h.Storage, "artifacts")}
	if h.Artifacts.Platform == "github" {
		repo := h.CI.Repo
		if repo == "" {
			repo = h.Repo
		}
		secret := s.secret
		if h.Secrets["artifact_github_token"] == "" {
			secret = func(string) (string, error) { return s.secret("owner_github_token") }
		}
		s.artifacts, err = artifacts.GitHub(repo, secret)
		if err != nil {
			return err
		}
	}
	switch h.Messaging.Platform {
	case config.Builtin:
		s.msg = s.builtin.Messaging()
	case "slack":
		s.msg = slack.New(h.Messaging.API, s.secret)
	case "discord":
		if h.Messaging.Server == "" {
			return fmt.Errorf("harness.yaml: messaging.server is missing; it is the Discord server's id")
		}
		s.msg = discord.New(h.Messaging.API, h.Messaging.Server, s.secret)
	default:
		return fmt.Errorf("harness.yaml: messaging platform %q is not supported; use builtin, discord or slack", h.Messaging.Platform)
	}
	switch h.Git.Platform {
	case config.Builtin:
		s.git = s.builtin
	case "github":
		s.git = github.New(h.Git.API, h.Git.Remote, h.Repo, s.secret)
	default:
		return fmt.Errorf("harness.yaml: git platform %q is not supported; use builtin or github", h.Git.Platform)
	}

	switch h.Issues.Platform {
	case config.Builtin:
		s.issues = s.builtin
		s.sharedIssues = h.Git.Platform == config.Builtin
	case "github":
		s.sharedIssues = h.Git.Platform == "github" && h.Issues.Repo == h.Repo && h.Issues.API == h.Git.API
		if s.sharedIssues {
			s.issues = s.git.(*github.Client)
		} else {
			s.issues = github.New(h.Issues.API, h.Issues.Remote, h.Issues.Repo, s.secret)
		}
	}
	switch h.CI.Platform {
	case config.Builtin:
		s.ci = s.builtin
	case "github":
		s.ci = github.New(h.CI.API, h.CI.Remote, h.CI.Repo, s.secret)
	}
	if s.builtin != nil {
		source := ""
		if h.Git.Platform != config.Builtin {
			source = s.mirrorDir()
		}
		s.builtin.ConfigureCI(source, h.Image, h.CI.Platform == config.Builtin)
		s.builtin.SetArtifacts(s.artifacts)
		s.builtin.OnChange(func() { s.notify(builtin.Key) })
	}
	return nil
}

// ErrNoRepo is New's answer when the built-in platform has no repository
// yet: make one with OpenBuiltin's Create or Import first.
var ErrNoRepo = errors.New("the built-in platform has no repository yet")

// OpenBuiltin opens the built-in platform harness.yaml's storage keeps.
func OpenBuiltin(h *config.Host) (*builtin.Platform, error) {
	name := strings.TrimPrefix(h.Repo, "you/")
	return builtin.Open(filepath.Join(h.Storage, "platform"), strings.ReplaceAll(name, "/", "-"))
}

// platforms is where each part is, for the app's pages.
func (s *Server) platforms() map[string]api.Platform {
	h := s.host
	place := func(name, url string) api.Platform {
		if name == config.Builtin {
			return api.Platform{Name: name, Builtin: true}
		}
		return api.Platform{Name: name, URL: url}
	}
	remote := strings.TrimRight(h.Git.Remote, "/")
	if remote == "" {
		remote = "https://github.com"
	}
	issueRemote := strings.TrimRight(h.Issues.Remote, "/")
	if issueRemote == "" {
		issueRemote = "https://github.com"
	}
	msg := ""
	switch h.Messaging.Platform {
	case "discord":
		msg = "https://discord.com/channels/" + h.Messaging.Server
	case "slack":
		msg = "https://app.slack.com/client"
	}
	return map[string]api.Platform{
		"messaging": place(h.Messaging.Platform, msg),
		"issues":    place(h.Issues.Platform, issueRemote+"/"+h.Issues.Repo+"/issues"),
		"git":       place(h.Git.Platform, remote+"/"+h.Repo),
	}
}

// Builtin is the built-in platform, or nil when no part is on it.
func (s *Server) Builtin() *builtin.Platform { return s.builtin }

func (s *Server) closeBuiltin() {
	if s.builtin != nil {
		s.builtin.Close()
	}
}

// Listen opens the harness's port, from harness.yaml, on 127.0.0.1, and
// on Linux on the containers' bridge too: the containers reach the harness
// at the bridge's gateway, and only they are on that network.
func (s *Server) Listen() ([]net.Listener, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.host.Port))
	if err != nil {
		return nil, err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	gw, err := s.rt.Gateway()
	if err != nil {
		ln.Close()
		return nil, err
	}
	if gw == "" {
		return []net.Listener{ln}, nil
	}
	gln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", gw, s.port))
	if err != nil {
		ln.Close()
		return nil, err
	}
	return []net.Listener{ln, gln}, nil
}

// Run runs the control plane, once Listen has opened its port, until ctx
// ends. On the way out it stops its running sessions; their tasks are
// queued again on the next start.
func (s *Server) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); s.schedule(ctx) }()
	go func() { defer wg.Done(); s.timers(ctx) }()
	go func() { defer wg.Done(); s.poll(ctx) }()
	if l, ok := s.msg.(platform.Listener); ok {
		wg.Add(1)
		go func() { defer wg.Done(); l.Listen(ctx, s.handle, s.press) }()
	}
	go s.reconcile(ctx)
	s.checkReady(ctx)
	s.poke()
	log.Printf("harness: serving %s on http://127.0.0.1:%d, storage %s", s.host.Repo, s.port, s.host.Storage)
	<-ctx.Done()
	wg.Wait()
	s.shutdown()
}

// recover loads state.db. A task that was running when the harness last
// stopped runs again: its container is gone, and the item's branch and
// thread are what lasts.
func (s *Server) recover() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = s.db.loadItems()
	byIssue := map[int]*Item{}
	for _, it := range s.items {
		byIssue[it.Issue] = it
		s.seq = max(s.seq, it.Seq)
	}
	for _, t := range s.db.loadTasks() {
		if t.ItemN != 0 {
			t.Item = byIssue[t.ItemN]
			if t.Item == nil || t.Item.State != "open" {
				s.db.deleteTask(t.ID)
				continue
			}
		}
		if t.Band == "running" {
			t.Band, t.Agent = "queued", ""
			t.Reason += "\nThe harness restarted during the last turn, so this one starts over from the branch."
			s.db.saveTask(t)
			if t.Item != nil {
				s.log(entry{Actor: "cp", Item: t.Item.Issue, Text: "restarted: the turn that was running when the harness stopped is queued again"})
			}
		}
		s.seq = max(s.seq, t.Seq)
		s.tasks = append(s.tasks, t)
	}
	var seq int
	fmt.Sscan(s.db.get("seq"), &seq)
	s.seq = max(s.seq, seq)
}

// next is the next sequence number, which orders tasks and items and names
// sessions. Called with the lock held.
func (s *Server) next() int {
	s.seq++
	s.db.set("seq", fmt.Sprint(s.seq))
	return s.seq
}

// shutdown stops the sessions still running. Their tasks stay in state.db
// as running, so the next start queues them again.
func (s *Server) shutdown() {
	s.mu.Lock()
	var names []string
	for _, sess := range s.sessions {
		names = append(names, "harness-"+sess.ID)
		if sess.Task.cancel != nil {
			sess.Task.cancel()
		}
	}
	s.mu.Unlock()
	for _, n := range names {
		s.rt.Stop(n)
	}
	done := make(chan struct{})
	go func() { s.runs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	s.closeBuiltin()
}

// changed tells the pages showing State that it changed.
func (s *Server) changed() { s.notify(StateKey) }

func (s *Server) notify(key string) {
	if s.change != nil {
		s.change(key)
	}
}

// StateKey is what State depends on: a live function that shows it watches
// it with desktop.Watch.
const StateKey = "harness"

func hostSecrets(h *config.Host) platform.Secret {
	legacy := secrets(h.Secrets)
	return func(name string) (string, error) {
		if h.Secrets[name] == "file:"+name && filepath.Base(name) == name {
			raw, err := os.ReadFile(filepath.Join(h.Storage, "secrets", name))
			if err != nil {
				return "", err
			}
			return strings.TrimSuffix(string(raw), "\n"), nil
		}
		return legacy(name)
	}
}

// secrets runs each secret's command on the host every time it is asked
// for, so a rotated secret is used at once. Nothing is cached.
func secrets(cmds map[string]string) platform.Secret {
	return func(name string) (string, error) {
		c, ok := cmds[name]
		if !ok {
			return "", fmt.Errorf("harness.yaml: no secret %s under secrets:", name)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/bin/sh", "-c", c).Output()
		if err != nil {
			return "", fmt.Errorf("secret %s: its command failed: %v", name, err)
		}
		return strings.TrimSuffix(string(out), "\n"), nil
	}
}

// loadRepo reads repo.yaml and every project.yaml from main.
func (s *Server) loadRepo(ctx context.Context) error {
	raw, err := s.mirrorGit(ctx, "show", "main:repo.yaml")
	if err != nil {
		if s.host.Git.Platform != config.Builtin {
			return fmt.Errorf("the repo has no repo.yaml at its root on main")
		}
		// A repository brought in from elsewhere may have none yet.
		raw = string(config.DefaultRepo)
	}
	r, err := config.ParseRepo([]byte(raw))
	if err != nil {
		return err
	}
	for bot, b := range r.Bots {
		for _, a := range b.AllAgents() {
			if _, ok := agent.Get(a); !ok {
				return fmt.Errorf("repo.yaml: bots.%s: %s is not an agent this harness knows (%s)", bot, a, strings.Join(agent.Names(), ", "))
			}
		}
	}
	var projects []api.Project
	layout, err := r.Layout()
	if err != nil {
		return err
	}
	list, _ := s.mirrorGit(ctx, "ls-tree", "--name-only", "main", layout.Directory+"/")
	for _, dir := range strings.Fields(list) {
		raw, err := s.mirrorGit(ctx, "show", "main:"+dir+"/"+layout.File)
		if err != nil {
			continue
		}
		p, err := config.ParseProject(filepath.Base(dir), []byte(raw))
		if err != nil {
			return err
		}
		ap := api.Project{Name: p.Name, Modes: []string{}, Released: p.Build != nil}
		if p.Run != nil {
			ap.Modes = p.Run.Modes
		}
		projects = append(projects, ap)
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	s.mu.Lock()
	s.repo, s.projects = r, projects
	s.mu.Unlock()
	return nil
}

// Routes are what the harness serves over HTTP, beside the desktop app's
// own: its state, for the launcher, which waits for an idle moment to
// update it, Slack's webhooks, the commands bots call from their
// containers, and the provider proxy.
func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		if s.authorize != nil && !s.authorize(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		writeJSON(w, s.State())
	})
	mux.HandleFunc("POST /webhooks/slack", s.slackWebhook)
	mux.HandleFunc("GET /cmd", s.listCommands)
	mux.HandleFunc("POST /cmd/{name}", s.command)
	mux.HandleFunc("/provider/{agent}/{path...}", s.proxy)
	if s.builtin != nil && s.host.Git.Platform == config.Builtin {
		// The built-in repository, to clone and push to, for whoever the
		// server lets in.
		mux.HandleFunc("/git/", func(w http.ResponseWriter, r *http.Request) {
			if s.authorize == nil || !s.authorize(r) {
				http.Error(w, "this server needs its token", http.StatusUnauthorized)
				return
			}
			s.builtin.Serve(w, r)
		})
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (s *Server) slackWebhook(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	events, reply, err := s.msg.Webhook(r, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	if reply != nil {
		w.Write(reply)
		return
	}
	for _, e := range events {
		s.handle(e)
	}
}

func now() string { return time.Now().Format("15:04") }

// log writes one entry to the audit log. Called with the lock held.
func (s *Server) log(e entry) {
	s.db.audit(e)
}

// timers are the control plane's clock: discovery's free slots, the
// reconcile pass, and reading each agent's usage.
func (s *Server) timers(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	n := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		n++
		s.discoveryDue()
		if n%5 == 0 {
			s.readUsage(ctx)
			s.checkReady(ctx)
		}
		if n%30 == 0 {
			s.reconcile(ctx)
		}
	}
}

// writeGitWrapper is the git bots find first on their PATH. Reads pass
// straight through to git; a write says which harness command does it
// instead. The read-only .git mount, not this, is what stops a write.
func writeGitWrapper(path string) error {
	return os.WriteFile(path, []byte(`#!/bin/sh
# git, as bots see it. Reads pass through; writes say what to use instead.
# .git is mounted read-only, so a write would fail anyway: this only explains.
case "$1" in
  commit|add)
    use="harness commit --message <message>, which commits everything and pushes it" ;;
  merge|pull|rebase|fetch)
    use="harness sync, which merges main into the branch and leaves any conflict markers for you" ;;
  restore|checkout|reset|stash|clean)
    use="harness restore <path>, which reverts a file" ;;
  rm|mv)
    use="harness rm <path>, which deletes a file" ;;
  push|tag|switch|cherry-pick|revert|am|branch|worktree|gc|config)
    if [ "$1" = branch ] && [ $# -eq 1 ]; then exec /usr/bin/git "$@"; fi
    use="nothing: only the harness writes git" ;;
  *) exec /usr/bin/git "$@" ;;
esac
if [ "$HARNESS_BOT" != implementer ]; then
  echo "git $1: git is read-only for the $HARNESS_BOT." >&2
else
  echo "git $1: .git is read-only here. Use $use." >&2
fi
exit 1
`), 0o755)
}
