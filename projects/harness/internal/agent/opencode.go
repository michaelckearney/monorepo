package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// opencode runs `opencode run` on the prompt, on a model the host serves
// with an OpenAI-compatible API: harness.yaml's agents.opencode names its
// address (api) and the model's id (model). Every tool is allowed: the
// container is the sandbox.
type opencode struct{}

func (opencode) Name() string { return "opencode" }

func (opencode) Command(s Session) []string {
	return []string{"sh", "-c", fmt.Sprintf(`exec opencode run "$(cat %s)"`, s.Prompt)}
}

func (opencode) Env(s Session) []string {
	config, _ := json.Marshal(map[string]any{
		"$schema":    "https://opencode.ai/config.json",
		"autoupdate": false,
		"share":      "disabled",
		"model":      "harness/" + s.Model,
		"permission": map[string]string{"edit": "allow", "bash": "allow", "webfetch": "allow"},
		"provider": map[string]any{
			"harness": map[string]any{
				"npm":  "@ai-sdk/openai-compatible",
				"name": "harness",
				// No timeout: a model gateway holds a request while it loads
				// the model, which can take minutes.
				"options": map[string]any{"baseURL": s.Proxy, "apiKey": s.Token, "timeout": false},
				"models":  map[string]any{s.Model: map[string]any{"name": s.Model, "tool_call": true}},
			},
		},
	})
	return []string{"OPENCODE_CONFIG_CONTENT=" + string(config)}
}

// Provider has no default: harness.yaml names the host's model server.
func (opencode) Provider() string { return "" }

// Credential sends none: the host's model server is its own.
func (opencode) Credential(r *http.Request, secret func(string) (string, error)) error { return nil }

func (opencode) Usage(h http.Header) (int, bool) { return 0, false }

func (opencode) UsagePath() string { return "" }

func init() { register(opencode{}) }
