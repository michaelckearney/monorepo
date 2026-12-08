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
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Host is harness.yaml, read from the folder harness start runs in. Only
// whoever runs the host can change it. Secrets are commands, never values.
type Host struct {
	Repo      string            `yaml:"repo"` // owner/name: the one monorepo this server works on
	Messaging Messaging         `yaml:"messaging"`
	Issues    Integration       `yaml:"issues"`
	Git       GitConfig         `yaml:"git"`
	Secrets   map[string]string `yaml:"secrets"`
	// Agents overrides an agent's provider address, which is how a dev
	// build points the provider proxy at the fixture's fake provider.
	Agents map[string]AgentHost `yaml:"agents"`
	// Containers is the container runtime: docker or podman.
	Containers string `yaml:"containers"`
	Port       int    `yaml:"port"`
	Storage    string `yaml:"storage"`
	// Poll is how often the harness asks GitHub what changed.
	Poll time.Duration `yaml:"poll"`
}

// Integration names a platform. API overrides the platform's own address,
// which is how a dev build points the harness at the fixture's fake sites.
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
	Prompt string   `yaml:"prompt"`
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
	Test      *Command  `yaml:"test"`
	Build     *Command  `yaml:"build"`
	Framework yaml.Node `yaml:"framework"`
}

type Command struct {
	Command   string     `yaml:"command"`
	Artifacts []Artifact `yaml:"artifacts"` // build only
}

// Run is how a branch of the project runs on your computer, started from
// the desktop app: Container runs in the environment image, to build the
// branch or serve it, then Host runs on your computer, to open what it
// made. Host starts once Container finishes, or answers on HARNESS_PORT,
// and the run ends when Host does, or when you stop it. With no Host, the
// run is Container alone.
type Run struct {
	Modes     []string `yaml:"modes"`
	Container string   `yaml:"container"`
	Host      string   `yaml:"host"`
}

type Artifact struct {
	Source string `yaml:"source"`
	Target string `yaml:"target"`
}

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

// LoadHost reads harness.yaml in dir.
func LoadHost(dir string) (*Host, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "harness.yaml"))
	if err != nil {
		return nil, fmt.Errorf("no harness.yaml in %s: harness start reads it from the folder it runs in", dir)
	}
	h := &Host{Containers: "docker", Port: 8080, Storage: "~/.harness", Poll: 15 * time.Second}
	if err := strict(raw, h, "harness.yaml"); err != nil {
		return nil, err
	}
	if !strings.Contains(h.Repo, "/") {
		return nil, fmt.Errorf("harness.yaml: repo must be owner/name, like repo: alex/monorepo")
	}
	if h.Containers != "docker" && h.Containers != "podman" {
		return nil, fmt.Errorf("harness.yaml: containers must be docker or podman")
	}
	if strings.HasPrefix(h.Storage, "~/") {
		home, _ := os.UserHomeDir()
		h.Storage = filepath.Join(home, h.Storage[2:])
	}
	if !filepath.IsAbs(h.Storage) {
		h.Storage = filepath.Join(dir, h.Storage)
	}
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
	return r, nil
}

// ParseProject reads one project.yaml's contents.
func ParseProject(name string, raw []byte) (*Project, error) {
	p := &Project{Name: name}
	if err := strict(raw, p, "projects/"+name+"/project.yaml"); err != nil {
		return nil, err
	}
	if r := p.Run; r != nil && (len(r.Modes) == 0 || strings.TrimSpace(r.Container) == "") {
		return nil, fmt.Errorf("projects/%s/project.yaml: run needs modes, and a container command", name)
	}
	return p, nil
}
