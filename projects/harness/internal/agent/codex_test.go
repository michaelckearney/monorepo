package agent

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexUsageIsTheTighterWindow(t *testing.T) {
	h := http.Header{}
	h.Set("X-Codex-Primary-Used-Percent", "81.4")
	h.Set("X-Codex-Primary-Reset-At", "1765944000")
	h.Set("X-Codex-Secondary-Used-Percent", "40")
	h.Set("X-Codex-Secondary-Reset-At", "1766400000")
	left, resets, ok := codex{}.Usage(h)
	if !ok || left != 19 || !resets.Equal(time.Unix(1765944000, 0)) {
		t.Errorf("got %d%% left until %v (%v), want 19%% until the primary window's reset", left, resets, ok)
	}
	h.Set("X-Codex-Secondary-Used-Percent", "95")
	if left, resets, _ = (codex{}).Usage(h); left != 5 || !resets.Equal(time.Unix(1766400000, 0)) {
		t.Errorf("got %d%% left until %v, want 5%% until the secondary window's reset", left, resets)
	}
	if _, _, ok := (codex{}).Usage(http.Header{}); ok {
		t.Error("a reply without usage says nothing")
	}
}

// signIn is an auth.json as `codex login` writes it.
func signIn(access, refresh string) string {
	b, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]string{
		"id_token":      unsignedJWT(map[string]any{"https://api.openai.com/auth": map[string]string{"chatgpt_account_id": "acct"}}),
		"access_token":  access,
		"refresh_token": refresh,
	}})
	return string(b)
}

func expiring(in time.Duration) string {
	return unsignedJWT(map[string]any{"exp": time.Now().Add(in).Unix()})
}

func TestCodexCredentialRefreshesAndKeepsTheTokens(t *testing.T) {
	var spent []string
	fresh := expiring(time.Hour)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		if in["grant_type"] != "refresh_token" || in["client_id"] != codexClientID {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		spent = append(spent, in["refresh_token"])
		json.NewEncoder(w).Encode(map[string]string{"access_token": fresh, "refresh_token": "r2"})
	}))
	defer srv.Close()
	codexRefreshURL = srv.URL
	defer func() { codexRefreshURL = "https://auth.openai.com/oauth/token" }()

	secret := signIn(expiring(time.Minute), "r1")
	h := Host{Dir: t.TempDir(), Secret: func(name string) (string, error) {
		if name != "codex_auth" {
			return "", errors.New("no secret " + name)
		}
		return secret, nil
	}}
	send := func() *http.Request {
		t.Helper()
		r, _ := http.NewRequest("POST", "https://chatgpt.com/backend-api/codex/responses", nil)
		r.Header.Set("ChatGPT-Account-ID", "from-the-container")
		if err := (codex{}).Credential(r, h); err != nil {
			t.Fatal(err)
		}
		return r
	}

	// An access token about to expire is refreshed, and the new tokens kept.
	r := send()
	if r.Header.Get("Authorization") != "Bearer "+fresh || r.Header.Get("ChatGPT-Account-ID") != "acct" {
		t.Fatalf("sent %q for %q, want the refreshed token for acct", r.Header.Get("Authorization"), r.Header.Get("ChatGPT-Account-ID"))
	}
	var kept codexTokens
	b, _ := os.ReadFile(filepath.Join(h.Dir, "codex.json"))
	if json.Unmarshal(b, &kept) != nil || kept.RefreshToken != "r2" {
		t.Fatalf("kept %s, want the new refresh token", b)
	}

	// The kept tokens are used from then on: the spent refresh token in
	// codex_auth is not used again.
	send()
	if len(spent) != 1 || spent[0] != "r1" {
		t.Fatalf("spent %v, want only r1", spent)
	}

	// A new sign-in in codex_auth replaces the kept tokens.
	other := expiring(time.Hour)
	secret = signIn(other, "r3")
	if r = send(); r.Header.Get("Authorization") != "Bearer "+other {
		t.Fatalf("sent %q, want the new sign-in's token", r.Header.Get("Authorization"))
	}
}

func unsignedJWT(claims any) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]string{"alg": "none", "typ": "JWT"}) + "." + enc(claims) + ".harness"
}
