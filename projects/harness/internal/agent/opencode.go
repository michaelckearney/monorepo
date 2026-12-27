package agent

import (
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

func (opencode) Command(s Session) []string { return plan("opencode", s).Command }
func (opencode) Env(s Session) []string     { return plan("opencode", s).Env }
func (opencode) Provider() string           { return plan("opencode", Session{}).Provider }

// Credential sends none: the host's model server is its own.
func (opencode) Credential(r *http.Request, h Host) error { return nil }

func (opencode) Usage(h http.Header) (int, time.Time, bool) { return 0, time.Time{}, false }

func (opencode) UsagePath() string { return "" }

func init() { register(opencode{}) }
