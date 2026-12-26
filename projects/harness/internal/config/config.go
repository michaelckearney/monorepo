// Package config reads the harness's three files: harness.yaml on the host,
// and repo.yaml and projects/*/project.yaml in the repo.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Host is harness.yaml, read from the folder harness start runs in. Only
// whoever runs the host can change it. Secrets are commands, never values.
//
// Messaging, issues, Git, CI, artifacts and the environment image can be configured separately.
type Host struct {
	// Repo is the one monorepo this server works on: owner/name on GitHub,
	// or its name on the built-in platform, where it is you/<name>.
	Repo      string            `yaml:"repo"`
	Messaging Messaging         `yaml:"messaging"`
	Issues    RepoIntegration   `yaml:"issues"`
	CI        RepoIntegration   `yaml:"ci"`
	Artifacts Integration       `yaml:"artifacts"`
	Image     string            `yaml:"image"`
	Git       GitConfig         `yaml:"git"`
	Secrets   map[string]string `yaml:"secrets"`
	// Agents overrides an agent's provider address, which is how a dev
	// build points the provider proxy at the fixture's fake provider.
	Agents map[string]AgentHost `yaml:"agents"`
	// Containers is the container runtime: docker or podman.
	Containers string `yaml:"containers"`
	Port       int    `yaml:"port"`
	// Storage is the folder harness.yaml is in, where the harness keeps
	// everything else: ~/.harness/server for harness start.
	Storage string `yaml:"-"`
	// Poll is how often the harness asks GitHub what changed.
	Poll time.Duration `yaml:"poll"`
}

// Builtin is the built-in platform's name.
const Builtin = "builtin"

// Integration names a platform: builtin, the default, or a third party's.
// API overrides a third party's own address.
type Integration struct {
	Platform string `yaml:"platform"`
	API      string `yaml:"api"`
}

// AgentHost is one agent's host settings. API is where the provider proxy
// forwards its requests, instead of the agent's own provider, and Model the
// model it runs, where the agent needs one named: opencode does, as a
// local model's id.
type AgentHost struct {
	API   string `yaml:"api"`
	Model string `yaml:"model"`
}

type Messaging struct {
	Integration `yaml:",inline"`
	// Server is the Discord server's id. Slack has none: its token is for
	// one workspace.
	Server string `yaml:"server"`
}

type GitConfig struct {
	Integration `yaml:",inline"`
	// Remote is where repositories are cloned from, such as https://github.com.
	Remote string `yaml:"remote"`
}

type RepoIntegration struct {
	GitConfig `yaml:",inline"`
	Repo      string `yaml:"repo"`
}

// Repo is repo.yaml at the repo's root.
type Repo struct {
	// Version is the harness major version the repo runs on.
	Version int            `yaml:"version"`
	Bots    map[string]Bot `yaml:"bots"`
	// Limits are per agent.
	Limits map[string]Limit `yaml:"limits"`
}

// Bot is one bot's settings: the agents it runs on, in fallback order, and
// the repo's prompt, added after the built-in one.
type Bot struct {
	Agents []string `yaml:"agents"`
	// RepoAgents is the implementer's only: the agents for an item for the
	// whole repo, while Agents are for an item in one project. The
	// framework and what projects share are harder to change well than a
	// project, so they can go to a stronger model.
	RepoAgents []string `yaml:"repo_agents"`
	Prompt     string   `yaml:"prompt"`
	// Discovery only: what it looks for, and how many of its items can be
	// open at once, which is all that paces it.
	Tasks map[string]Task `yaml:"tasks"`
	Cap   int             `yaml:"cap"`
}

type Task struct {
	Prompt string `yaml:"prompt"`
}

// Limit is one agent's limits: how many tasks run at once, and the usage
// that must be left, in percent of both windows, to start one.
type Limit struct {
	MaxRunning int `yaml:"max_running"`
	MinLeft    int `yaml:"min_left"`
}

// Project is one projects/<name>/project.yaml. The framework field is the
// framework's own, and opaque to the harness.
type Project struct {
	Name      string    `yaml:"-"`
	Run       *Run      `yaml:"run"`
	Test      *Tests    `yaml:"test"`
	Build     *Command  `yaml:"build"`
	Framework yaml.Node `yaml:"framework"`
}

type Tests struct {
	Local string `yaml:"local"`
	CI    string `yaml:"ci"`
}

type Command struct {
	Command string `yaml:"command"`
}

// Run is how a branch of the project runs on your computer, started from
// the desktop app: Command, a shell script, runs in the project's folder
// of the branch, in the mode you pick, and the run ends when it exits or
// you stop it. It may use docker, with HARNESS_IMAGE, the environment
// image, and HARNESS_SRC, the branch's code (see the repo's README).
type Run struct {
	Modes   []string `yaml:"modes"`
	Command string   `yaml:"command"`
}

// DefaultRepo is repo.yaml for a repository that has none, and the one a
// new repository starts with: every bot on Claude Code, one session at a
// time, and no discovery, which needs tasks of its own.
var DefaultRepo = []byte(`# The harness's settings for this repo: which agent each bot runs on, in
# fallback order, and what the bots add to their built-in prompts.
version: 1
bots:
  chat:
    agents: [claude-code]
  implementer:
    agents: [claude-code]
    repo_agents: [claude-code]
  coordinator:
    agents: [claude-code]
limits:
  claude-code: { max_running: 1, min_left: 20 }
`)

// Bots are the four built-in bots, in the order they are shown.
var Bots = []string{"chat", "implementer", "discovery", "coordinator"}

func strict(raw []byte, v any, name string) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %v", name, err)
	}
	return nil
}

// ServerDir is where harness start keeps its harness.yaml and everything
// else: ~/.harness/server.
func ServerDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".harness", "server"), nil
}

// LoadHost reads harness.yaml in dir, the folder the harness keeps
// everything in.
func LoadHost(dir string) (*Host, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "harness.yaml"))
	if err != nil {
		return nil, fmt.Errorf("no harness.yaml in %s: harness start reads it from the folder it runs in", dir)
	}
	h := &Host{Containers: "docker", Port: 8080, Poll: 15 * time.Second}
	if err := strict(raw, h, "harness.yaml"); err != nil {
		return nil, err
	}
	for _, part := range []*string{&h.Messaging.Platform, &h.Git.Platform} {
		if *part == "" {
			*part = Builtin
		}
	}
	for _, part := range []*RepoIntegration{&h.Issues, &h.CI} {
		if part.Platform == "" {
			part.Platform = h.Git.Platform
		}
		if part.Platform == "github" && h.Git.Platform == "github" {
			if part.Repo == "" {
				part.Repo = h.Repo
			}
			if part.Repo == h.Repo {
				if part.API == "" {
					part.API = h.Git.API
				}
				if part.Remote == "" {
					part.Remote = h.Git.Remote
				}
			}
		}
	}
	for _, part := range []struct {
		name string
		cfg  RepoIntegration
	}{{"issues", h.Issues}, {"ci", h.CI}} {
		switch part.cfg.Platform {
		case Builtin:
		case "github":
			if owner, repo, ok := strings.Cut(part.cfg.Repo, "/"); !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
				return nil, fmt.Errorf("harness.yaml: %s.repo must be owner/name for GitHub", part.name)
			}
		default:
			return nil, fmt.Errorf("harness.yaml: %s.platform must be builtin or github", part.name)
		}
	}
	if h.Git.Platform == Builtin {
		name := strings.TrimPrefix(h.Repo, "you/")
		if name == "" {
			name = "repo"
		}
		if strings.ContainsAny(name, "/\\ ") {
			return nil, fmt.Errorf("harness.yaml: on the built-in platform, repo is a name, like repo: monorepo")
		}
		h.Repo = "you/" + name
	} else if !strings.Contains(h.Repo, "/") {
		return nil, fmt.Errorf("harness.yaml: repo must be owner/name, like repo: alex/monorepo")
	}
	if h.Artifacts.Platform == "" {
		h.Artifacts.Platform = h.CI.Platform
	}
	if h.Artifacts.Platform != Builtin && h.Artifacts.Platform != "github" {
		return nil, fmt.Errorf("harness.yaml: artifacts.platform must be builtin or github")
	}
	if h.CI.Platform == "github" && h.Artifacts.Platform != "github" {
		return nil, fmt.Errorf("GitHub CI needs the GitHub artifact store")
	}
	if h.Image == "" {
		switch {
		case h.CI.Platform == Builtin:
			h.Image = "harness.local/" + strings.ToLower(strings.TrimPrefix(h.Repo, "you/"))
		case h.CI.Platform == "github":
			h.Image = "ghcr.io/" + strings.ToLower(h.CI.Repo)
		}
	}
	if h.Containers != "docker" && h.Containers != "podman" {
		return nil, fmt.Errorf("harness.yaml: containers must be docker or podman")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	h.Storage = abs
	return h, nil
}

// ParseRepo reads repo.yaml's contents.
func ParseRepo(raw []byte) (*Repo, error) {
	r := &Repo{}
	if err := strict(raw, r, "repo.yaml"); err != nil {
		return nil, err
	}
	if r.Version == 0 {
		return nil, fmt.Errorf("repo.yaml: version is missing; name the harness major version, like version: 1")
	}
	if d, ok := r.Bots["discovery"]; ok {
		if d.Cap < 1 {
			return nil, fmt.Errorf("repo.yaml: bots.discovery.cap must be at least 1")
		}
		if len(d.Tasks) == 0 {
			return nil, fmt.Errorf("repo.yaml: bots.discovery needs at least one task")
		}
	}
	for name, b := range r.Bots {
		if name != "implementer" && len(b.RepoAgents) > 0 {
			return nil, fmt.Errorf("repo.yaml: repo_agents is the implementer's only, not %s's", name)
		}
		if name != "discovery" && (len(b.Tasks) > 0 || b.Cap != 0) {
			return nil, fmt.Errorf("repo.yaml: tasks and cap are discovery's only, not %s's", name)
		}
		known := false
		for _, b := range Bots {
			known = known || b == name
		}
		if !known {
			return nil, fmt.Errorf("repo.yaml: %s is not a bot; the bots are %s", name, strings.Join(Bots, ", "))
		}
	}
	if i, ok := r.Bots["implementer"]; ok && len(i.RepoAgents) == 0 {
		return nil, fmt.Errorf("repo.yaml: bots.implementer needs repo_agents, the agents for items for the whole repo, as well as agents, for items in one project")
	}
	return r, nil
}

// AllAgents is every agent the bot may run on.
func (b Bot) AllAgents() []string {
	all := append([]string{}, b.Agents...)
	for _, a := range b.RepoAgents {
		if !slices.Contains(all, a) {
			all = append(all, a)
		}
	}
	return all
}

// ParseProject reads one project.yaml's contents.
func ParseProject(name string, raw []byte) (*Project, error) {
	p := &Project{Name: name}
	if err := strict(raw, p, "projects/"+name+"/project.yaml"); err != nil {
		return nil, err
	}
	if t := p.Test; t != nil && (strings.TrimSpace(t.Local) == "" || strings.TrimSpace(t.CI) == "") {
		return nil, fmt.Errorf("projects/%s/project.yaml: test needs local and ci commands", name)
	}
	if r := p.Run; r != nil && (len(r.Modes) == 0 || strings.TrimSpace(r.Command) == "") {
		return nil, fmt.Errorf("projects/%s/project.yaml: run needs modes, and a command", name)
	}
	return p, nil
}
