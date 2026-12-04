package agent

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

// claude is Claude Code, on a Claude subscription. The container runs
// `claude -p` on the prompt, with every tool allowed: the container is the
// sandbox, and git in it is read-only. Claude Code sends its requests to
// the proxy with the session's token as its API key; the proxy sends them
// on to Anthropic with the subscription's token, the host's secret
// claude_code_oauth_token, which `claude setup-token` makes.
type claude struct{}

func (claude) Name() string { return "claude-code" }

func (claude) Command(s Session) []string {
	model := ""
	if s.Model != "" {
		model = " --model " + s.Model
	}
	return []string{"sh", "-c", fmt.Sprintf("exec claude -p --dangerously-skip-permissions%s < %s", model, s.Prompt)}
}

func (claude) Env(s Session) []string {
	return []string{
		"ANTHROPIC_BASE_URL=" + s.Proxy,
		"ANTHROPIC_API_KEY=" + s.Token,
		"DISABLE_AUTOUPDATER=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		// The container is the sandbox: this lets it skip permissions.
		"IS_SANDBOX=1",
	}
}

func (claude) Provider() string { return "https://api.anthropic.com" }

// oauthBeta is the anthropic-beta flag a subscription's token needs.
const oauthBeta = "oauth-2025-04-20"

func (claude) Credential(r *http.Request, secret func(string) (string, error)) error {
	token, err := secret("claude_code_oauth_token")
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
// utilization Anthropic reports for the five-hour and seven-day windows.
func (claude) Usage(h http.Header) (int, bool) {
	used, ok := -1.0, false
	for _, w := range []string{"5h", "7d"} {
		if u, err := strconv.ParseFloat(h.Get("Anthropic-Ratelimit-Unified-"+w+"-Utilization"), 64); err == nil {
			used, ok = math.Max(used, u), true
		}
	}
	if !ok {
		return 0, false
	}
	return max(0, 100-int(math.Round(used*100))), true
}

// UsagePath is empty: Anthropic has no request that only reports usage.
func (claude) UsagePath() string { return "" }

func init() { register(claude{}) }
