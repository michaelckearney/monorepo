package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// opencode runs `opencode run` on the prompt, on a model the host serves
// with an OpenAI-compatible API: harness.yaml's agents.opencode names its
// address (api) and the model's id (model). Every tool is allowed: the
// container is the sandbox.
type opencode struct{}

func (opencode) Name() string { return "opencode" }

func (opencode) Pin() Pin {
	const rel = "https://github.com/anomalyco/opencode/releases/download/v1.19.6/"
	return Pin{Version: "1.19.6", Program: "opencode", Builds: map[string]Build{
		"arm64": {URL: rel + "opencode-linux-arm64.tar.gz", SHA256: "5b68c1f4c5e75b4134e664cc8f36d634d64208d4fcfe5bcf3b48bab699c2dbac", Archive: true},
		"amd64": {URL: rel + "opencode-linux-x64.tar.gz", SHA256: "47734e08968b30cc22a0bffb6d9feeed76ad4aa743213a12122040392d09a057", Archive: true},
	}}
}

func (opencode) Command(s Session) []string {
	// A session another agent's turns were moved into is imported first.
	imp := State + "/" + opencodeImport
	// The model is named on each run: a continued session's messages name
	// the model they were made with, which may not be this one.
	cont := " --model harness/" + s.Model
	if s.Continue {
		cont += " --continue"
	}
	return []string{"sh", "-c", fmt.Sprintf(`if [ -f %[1]s ]; then %[2]s import %[1]s >/dev/null && rm %[1]s || exit 1; fi; exec %[2]s run --format json%[3]s "$(cat %[4]s)" > /result/answer`, imp, s.Program, cont, s.Prompt)}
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
				// Images are declared, or opencode leaves out the screenshots
				// a bot reads: the models the harness runs take them.
				"models": map[string]any{s.Model: map[string]any{
					"name": s.Model, "tool_call": true, "attachment": true,
					"modalities": map[string]any{"input": []string{"text", "image"}, "output": []string{"text"}},
				}},
			},
		},
	})
	// Its sessions, in the folder the harness keeps.
	return []string{"OPENCODE_CONFIG_CONTENT=" + string(config), "XDG_DATA_HOME=" + State}
}

// Provider has no default: harness.yaml names the host's model server.
func (opencode) Provider() string { return "" }

// Credential sends none: the host's model server is its own.
func (opencode) Credential(r *http.Request, h Host) error { return nil }

func (opencode) Usage(h http.Header) (int, time.Time, bool) { return 0, time.Time{}, false }

func (opencode) UsagePath() string { return "" }

func init() { register(opencode{}) }
