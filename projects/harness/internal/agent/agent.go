// Package agent is the AgentRuntime interface: how a session's container
// starts each coding agent, and how the provider proxy speaks for it.
// Provider differences stay in the adapter.
package agent

import (
	"net/http"
	"sort"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// Output is a fresh directory for one run. The transcript is kept
// separately and survives the container.
const Output = "/result"

// Session is what an adapter needs to start an agent in a container. The
// prompt and starting context are files in /session.
type Session struct {
	Bot     string
	Prompt  string // path in the container
	Context string // path in the container
	// Proxy is the provider proxy's address for this agent, and Token the
	// session's token, which is all the container gets.
	Proxy, Token string
	// Model is the model harness.yaml names for the agent, if any.
	Model string
	// Program is the agent's CLI, its pinned build, in the container.
	Program string
	// Continue is whether to continue the last session kept in State,
	// rather than start a new one.
	Continue bool
}

type Runtime interface {
	Name() string
	// FinalReply reads only the answer to the just-completed turn, from
	// the agent's own output. An empty answer means it ended with a tool.
	FinalReply(output string) (string, error)
	// Pin is the agent's CLI: the version this harness supports, and where
	// to download it.
	Pin() Pin
	// Command is what the container runs, and Env the agent's own
	// settings. The agent's CLI is Session.Program.
	Command(s Session) []string
	Env(s Session) []string
	// Provider is where the proxy forwards the agent's requests, unless
	// harness.yaml names another address.
	Provider() string
	// Credential sets the real credential on a request the proxy
	// forwards, from the host's secrets.
	Credential(r *http.Request, h Host) error
	// Usage reads what is left of the agent's usage windows from a
	// provider's reply, in percent, and when the window that leaves the
	// least resets, zero if the reply doesn't say: ok is false when the
	// reply says nothing.
	Usage(h http.Header) (left int, resets time.Time, ok bool)
	// UsagePath is a cheap GET on the provider whose reply carries the
	// usage, so the harness can read it while no session runs; "" if none.
	UsagePath() string
	// Transcript reads the sessions the agent kept in state, the host's
	// folder mounted at State, as turns, oldest first.
	Transcript(state string) ([]api.Turn, error)
	// Seed writes turns, from another agent, as a session in this agent's
	// own format in state, so that its next run continues it.
	Seed(state, from string, turns []api.Turn) error
}

// Host is what Credential has of the host: its secrets, and a folder of
// the harness's where an agent may keep what it learns about its
// credential, such as a token it refreshed.
type Host struct {
	Secret func(name string) (string, error)
	Dir    string
}

var runtimes = map[string]Runtime{}

func register(r Runtime) { runtimes[r.Name()] = r }

// Get finds an agent by its name in repo.yaml.
func Get(name string) (Runtime, bool) {
	r, ok := runtimes[name]
	return r, ok
}

// Names are the agents this build knows.
func Names() []string {
	var out []string
	for n := range runtimes {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
