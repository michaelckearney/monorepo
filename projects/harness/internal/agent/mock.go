package agent

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// mock is the fixture's mock agent. It asks its provider, the fixture's
// fake model, what to do next, through the provider proxy as a real agent
// would, and does it. Only the fixture has it: EnableMock adds it.
type mock struct{}

func (mock) Name() string { return "mock" }

// Pin has no builds: the fixture builds the mock agent into the agents
// folder itself.
func (mock) Pin() Pin { return Pin{Version: "dev", Program: "agent"} }

func (mock) Command(s Session) []string {
	return []string{s.Program, "--bot", s.Bot, "--prompt", s.Prompt, "--context", s.Context}
}

func (mock) Env(s Session) []string {
	return []string{"MOCK_PROVIDER_URL=" + s.Proxy, "MOCK_PROVIDER_TOKEN=" + s.Token}
}

// Provider has no default: only the fixture's fake model speaks for mock.
func (mock) Provider() string { return "" }

func (mock) Credential(r *http.Request, h Host) error {
	key, err := h.Secret("mock_key")
	if err != nil {
		return err
	}
	r.Header.Set("X-Api-Key", key)
	return nil
}

// Usage is the lower of the two windows the fake model reports.
// It doesn't say when they reset: the harness reads it again at /usage.
func (mock) Usage(h http.Header) (int, time.Time, bool) {
	a, errA := strconv.Atoi(h.Get("X-Usage-Left-5h"))
	b, errB := strconv.Atoi(h.Get("X-Usage-Left-Week"))
	if errA != nil || errB != nil {
		return 0, time.Time{}, false
	}
	return min(a, b), time.Time{}, true
}

func (mock) UsagePath() string { return "/usage" }

func (mock) Transcript(state string) ([]api.Turn, error) {
	raw, err := os.ReadFile(filepath.Join(state, "history.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var turns []api.Turn
	err = json.Unmarshal(raw, &turns)
	return turns, err
}

func (mock) Seed(state, from string, turns []api.Turn) error {
	raw, err := json.Marshal(conversation(from, turns))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(state, "history.json"), raw, 0o600)
}

// EnableMock makes the mock agent one this harness knows. The fixture calls
// it before it starts its harness; nothing else does.
func EnableMock() { register(mock{}) }
