package agent

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// claude is Claude Code, on a Claude subscription. The container runs
// `claude -p` on the prompt, with every tool allowed: the container is the
// sandbox, and git in it is read-only. Claude Code sends its requests to
// the proxy with the session's token as its API key; the proxy sends them
// on to Anthropic with the subscription's token, the host's secret
// claude_code_oauth_token, which `claude setup-token` makes.
type claude struct{}

func (claude) Name() string { return "claude-code" }

// claudeDist is where Anthropic publishes Claude Code's native builds.
const claudeDist = "https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases/"

func (claude) Pin() Pin {
	const v = "2.1.336"
	return Pin{Version: v, Program: "claude", Builds: map[string]Build{
		"arm64": {URL: claudeDist + v + "/linux-arm64/claude", SHA256: "5b207a0c4799f8bc968e43015ea783449df6467bd5b4e44b565d199afaad1267"},
		"amd64": {URL: claudeDist + v + "/linux-x64/claude", SHA256: "5d3404165dbce2799e52375361a3704151c927cdb1c7d2b42ec7847aa21f26da"},
	}}
}

func (claude) Command(s Session) []string {
	model := ""
	if s.Model != "" {
		model = " --model " + s.Model
	}
	if s.Continue {
		model += " --continue"
	}
	return []string{"sh", "-c", fmt.Sprintf("exec %s -p --output-format json --dangerously-skip-permissions%s < %s > /result/answer", s.Program, model, s.Prompt)}
}

func (claude) Env(s Session) []string {
	return []string{
		"ANTHROPIC_BASE_URL=" + s.Proxy,
		"ANTHROPIC_API_KEY=" + s.Token,
		// Its sessions, in the folder the harness keeps.
		"CLAUDE_CONFIG_DIR=" + State,
		"DISABLE_AUTOUPDATER=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		// The container is the sandbox: this lets it skip permissions.
		"IS_SANDBOX=1",
	}
}

func (claude) Provider() string { return "https://api.anthropic.com" }

// oauthBeta is the anthropic-beta flag a subscription's token needs.
const oauthBeta = "oauth-2025-04-20"

func (claude) Credential(r *http.Request, h Host) error {
	token, err := h.Secret("claude_code_oauth_token")
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+token)
	beta := r.Header.Get("Anthropic-Beta")
	if !strings.Contains(beta, oauthBeta) {
		beta = strings.TrimPrefix(beta+","+oauthBeta, ",")
	}
	r.Header.Set("Anthropic-Beta", beta)
	return nil
}

// Usage is what is left of the subscription's tighter window, from the
// utilization Anthropic reports for the five-hour and seven-day windows,
// and when that window resets, which Anthropic gives in Unix seconds.
func (claude) Usage(h http.Header) (int, time.Time, bool) {
	used, ok := -1.0, false
	var resets time.Time
	for _, w := range []string{"5h", "7d"} {
		u, err := strconv.ParseFloat(h.Get("Anthropic-Ratelimit-Unified-"+w+"-Utilization"), 64)
		if err != nil || u <= used {
			continue
		}
		used, ok, resets = u, true, time.Time{}
		if sec, err := strconv.ParseInt(h.Get("Anthropic-Ratelimit-Unified-"+w+"-Reset"), 10, 64); err == nil {
			resets = time.Unix(sec, 0)
		}
	}
	if !ok {
		return 0, time.Time{}, false
	}
	return max(0, 100-int(math.Round(used*100))), resets, true
}

// UsagePath is empty: Anthropic has no request that only reports usage.
func (claude) UsagePath() string { return "" }

func init() { register(claude{}) }
