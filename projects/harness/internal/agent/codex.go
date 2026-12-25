package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// codex is OpenAI's Codex CLI, on a ChatGPT subscription. The container
// runs `codex exec` on the prompt, with approvals and Codex's own sandbox
// off: the container is the sandbox, and git in it is read-only.
//
// Codex's ChatGPT sign-in has an access token that expires and a refresh
// token that can be used once. The container never sees them: its Codex
// knows the proxy only as a Responses API provider, with the session's
// token as its key, so it does none of a ChatGPT sign-in's own checks. The
// proxy sends each request on to ChatGPT's Codex backend with the real
// access token and account. It keeps the tokens in the harness's
// credentials folder, and refreshes them there: the host's secret
// codex_auth, the auth.json `codex login` writes, is only where they start,
// and a new sign-in put there replaces them.
type codex struct{}

func (codex) Name() string { return "codex" }

func (codex) Pin() Pin {
	const v = "0.177.4"
	const rel = "https://github.com/openai/codex/releases/download/rust-v" + v + "/"
	// The package, not the bare program: the models run their tools
	// through codex-code-mode-host, which Codex finds next to itself.
	return Pin{Version: v, Program: "bin/codex", Builds: map[string]Build{
		"arm64": {URL: rel + "codex-package-aarch64-unknown-linux-musl.tar.gz", SHA256: "708fa553af00bb0ced3695b4d461517a27274aa95bb0d4431061e71f962c0f94", Archive: true},
		"amd64": {URL: rel + "codex-package-x86_64-unknown-linux-musl.tar.gz", SHA256: "5723c51c71532ed4b14f842a1378b1662ec893164613f639aa61a6bdb13248e9", Archive: true},
	}}
}

func (codex) Command(s Session) []string {
	opts := "--dangerously-bypass-approvals-and-sandbox --skip-git-repo-check --output-last-message " + Output + "/answer"
	if s.Model != "" {
		opts += " --model " + s.Model
	}
	// Continuing resumes the newest session in State, by its id, which
	// ends its file's name.
	run := fmt.Sprintf("exec %s exec %s - < %s", s.Program, opts, s.Prompt)
	if s.Continue {
		run = fmt.Sprintf(`last=$(ls -t %[1]s/sessions/*/*/*/rollout-*.jsonl 2>/dev/null | head -n 1)
if [ -n "$last" ]; then
  id=$(basename "$last" .jsonl | grep -oE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')
  exec %[2]s exec %[3]s resume "$id" - < %[4]s
fi
%[5]s`, State, s.Program, opts, s.Prompt, run)
	}
	return []string{"sh", "-c", fmt.Sprintf(`printf '%%s' "$HARNESS_CODEX_CONFIG" > %s/config.toml || exit 1
%s`, State, run)}
}

func (codex) Env(s Session) []string {
	// WebSockets are off: the proxy forwards HTTP.
	config := fmt.Sprintf(`model_provider = "harness"
check_for_update_on_startup = false

[model_providers.harness]
name = "harness"
base_url = %q
wire_api = "responses"
env_key = "HARNESS_CODEX_KEY"
supports_websockets = false
`, s.Proxy+"/backend-api/codex")
	return []string{
		"CODEX_HOME=" + State,
		"HARNESS_CODEX_CONFIG=" + config,
		"HARNESS_CODEX_KEY=" + s.Token,
	}
}

func (codex) Provider() string { return "https://chatgpt.com" }

// codexRefreshURL is where ChatGPT's refresh tokens are spent, and
// codexClientID the Codex CLI's OAuth client, which made them.
var codexRefreshURL = "https://auth.openai.com/oauth/token"

const codexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"

// codexTokens are a ChatGPT sign-in, as the harness keeps it. Seed is a
// hash of the refresh token in codex_auth it started from: a different one
// there is a new sign-in.
type codexTokens struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id"`
	Seed         string `json:"seed"`
}

var codexMu sync.Mutex

func (codex) Credential(r *http.Request, h Host) error {
	codexMu.Lock()
	defer codexMu.Unlock()
	t, err := codexSignIn(h)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+t.AccessToken)
	r.Header.Set("ChatGPT-Account-ID", t.AccountID)
	return nil
}

// codexSignIn is the sign-in to send, refreshed when its access token is
// about to expire. The caller holds codexMu.
func codexSignIn(h Host) (codexTokens, error) {
	raw, err := h.Secret("codex_auth")
	if err != nil {
		return codexTokens{}, err
	}
	var file struct {
		Tokens *codexTokens `json:"tokens"`
	}
	if err := json.Unmarshal([]byte(raw), &file); err != nil || file.Tokens == nil || file.Tokens.RefreshToken == "" {
		return codexTokens{}, errors.New("secret codex_auth: it is not the auth.json of a ChatGPT sign-in, which `codex login` writes")
	}
	sum := sha256.Sum256([]byte(file.Tokens.RefreshToken))
	seed := hex.EncodeToString(sum[:])
	path := filepath.Join(h.Dir, "codex.json")
	var kept codexTokens
	if b, err := os.ReadFile(path); err != nil || json.Unmarshal(b, &kept) != nil || kept.Seed != seed {
		kept = *file.Tokens
		kept.Seed = seed
		if err := keepCodex(path, kept); err != nil {
			return codexTokens{}, err
		}
	}
	if kept.AccountID == "" {
		kept.AccountID = jwtClaims(kept.IDToken).Auth.AccountID
	}
	if exp := jwtClaims(kept.AccessToken).Exp; time.Unix(exp, 0).After(time.Now().Add(5 * time.Minute)) {
		return kept, nil
	}
	if err := refreshCodex(&kept); err != nil {
		return codexTokens{}, err
	}
	return kept, keepCodex(path, kept)
}

// refreshCodex spends the refresh token for new tokens. ChatGPT answers
// with a new refresh token too, and the old one stops working.
func refreshCodex(t *codexTokens) error {
	body, _ := json.Marshal(map[string]string{"grant_type": "refresh_token", "client_id": codexClientID, "refresh_token": t.RefreshToken})
	resp, err := http.Post(codexRefreshURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("refreshing Codex's ChatGPT sign-in: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Error        any    `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusOK || out.AccessToken == "" {
		return fmt.Errorf("refreshing Codex's ChatGPT sign-in: %s %v: sign in again with `codex login` and replace the secret codex_auth", resp.Status, out.Error)
	}
	t.AccessToken = out.AccessToken
	if out.IDToken != "" {
		t.IDToken = out.IDToken
	}
	if out.RefreshToken != "" {
		t.RefreshToken = out.RefreshToken
	}
	return nil
}

func keepCodex(path string, t codexTokens) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(t)
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type claims struct {
	Exp  int64 `json:"exp"`
	Auth struct {
		AccountID string `json:"chatgpt_account_id"`
	} `json:"https://api.openai.com/auth"`
}

// jwtClaims reads a JWT's claims without checking its signature: the
// harness only reads its own tokens.
func jwtClaims(token string) claims {
	var c claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return c
	}
	json.Unmarshal(b, &c)
	return c
}

// Usage is what is left of the subscription's tighter window, from the
// percent used ChatGPT reports for its primary and secondary windows, and
// when that window resets, in Unix seconds.
func (codex) Usage(h http.Header) (int, time.Time, bool) {
	used, ok := -1.0, false
	var resets time.Time
	for _, w := range []string{"primary", "secondary"} {
		u, err := strconv.ParseFloat(h.Get("X-Codex-"+w+"-Used-Percent"), 64)
		if err != nil || u <= used {
			continue
		}
		used, ok, resets = u, true, time.Time{}
		if sec, err := strconv.ParseInt(h.Get("X-Codex-"+w+"-Reset-At"), 10, 64); err == nil {
			resets = time.Unix(sec, 0)
		}
	}
	if !ok {
		return 0, time.Time{}, false
	}
	return max(0, 100-int(math.Round(used))), resets, true
}

// UsagePath is empty: ChatGPT reports usage in a reply's body, not its
// headers.
func (codex) UsagePath() string { return "" }

func init() { register(codex{}) }
