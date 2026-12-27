package backend

import (
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
)

func TestManagedHost(t *testing.T) {
	settings := map[string]string{
		"repo": "owner/repo", "git": "github", "issues": "github", "ci": "github", "artifacts": "github",
		"messaging": "discord", "discord_server": "42", "opencode_model": "model/one", "opencode_api": "http://127.0.0.1:8000/v1",
	}
	secrets := map[string]bool{"github_app_id": true, "github_app_private_key": true, "discord_bot_token": true, "codex_auth": true}
	raw, err := hostConfig(settings, secrets)
	if err != nil {
		t.Fatal(err)
	}
	h, err := config.ParseHost(t.TempDir(), []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if h.Version != 1 || h.CI.Repo != "owner/repo" || h.Agents["opencode"].Model != "model/one" || h.Secrets["codex_auth"] != "file:codex_auth" || strings.Contains(raw, "$CREDENTIALS_DIRECTORY") {
		t.Fatal("wrong host configuration")
	}
	settings["opencode_model"] = "bad model;"
	if _, err := hostConfig(settings, secrets); err == nil {
		t.Fatal("accepted an invalid model")
	}
}
