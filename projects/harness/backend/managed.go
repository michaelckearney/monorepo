package backend

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/integrations"
)

func init() {
	fields := []desktop.HostField{{Key: "repo", Label: "Repository", Required: true, Group: "Repository"}, {Key: "image", Label: "Environment image", Group: "Repository"}}
	for _, role := range []string{"git", "issues", "ci", "artifacts", "messaging"} {
		fields = append(fields, desktop.HostField{Key: role, Label: strings.ToUpper(role[:1]) + role[1:], Group: "Platforms", Options: integrations.Options(role), Default: "builtin"})
	}
	for _, p := range integrations.All {
		for _, f := range p.Fields {
			fields = append(fields, desktop.HostField{Group: p.Title, Key: f.Key, Label: f.Label, Secret: f.Secret, Multiline: f.Multiline})
		}
	}
	desktop.RegisterHost(desktop.Host{Fields: fields, Docker: true, Port: 7420, Config: hostConfig, Serve: start})
}

var modelName = regexp.MustCompile("^[a-zA-Z0-9._/:+-]+$")

func hostConfig(values map[string]string, secrets map[string]bool) (string, error) {
	h := config.Host{Version: 1, Repo: values["repo"], Image: values["image"], Port: 7420, Containers: "docker", Poll: 15e9}
	h.Git.Platform = values["git"]
	h.Messaging.Platform = values["messaging"]
	h.Messaging.Server = values["discord_server"]
	h.Issues.Platform, h.Issues.Repo = values["issues"], values["issues_repo"]
	h.CI.Platform, h.CI.Repo = values["ci"], values["ci_repo"]
	h.Artifacts.Platform = values["artifacts"]
	h.Agents = map[string]config.AgentHost{
		"opencode":    {API: values["opencode_api"], Model: values["opencode_model"]},
		"codex":       {Model: values["codex_model"]},
		"claude-code": {Model: values["claude_model"]},
	}
	for name, a := range h.Agents {
		if a.Model != "" && !modelName.MatchString(a.Model) {
			return "", fmt.Errorf("invalid model for %s", name)
		}
		if a.API != "" {
			u, err := url.Parse(a.API)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return "", fmt.Errorf("invalid endpoint for %s", name)
			}
		}
	}
	if h.Git.Platform == "github" || h.CI.Platform == "github" || h.Issues.Platform == "github" {
		for _, key := range []string{"github_app_id", "github_app_private_key"} {
			if !secrets[key] {
				return "", fmt.Errorf("GitHub needs %s", key)
			}
		}
	}
	if h.Messaging.Platform == "discord" && !secrets["discord_bot_token"] {
		return "", fmt.Errorf("Discord needs a bot token")
	}
	if h.Messaging.Platform == "slack" && (!secrets["slack_token"] || !secrets["slack_signing_secret"]) {
		return "", fmt.Errorf("Slack needs a bot token and signing secret")
	}
	if h.Messaging.Platform == "discord" && h.Messaging.Server == "" {
		return "", fmt.Errorf("Discord needs a server ID")
	}
	h.Secrets = map[string]string{}
	for _, p := range integrations.All {
		for _, f := range p.Fields {
			if f.Secret && secrets[f.Key] {
				h.Secrets[f.Key] = "file:" + f.Key
			}
		}
	}
	raw, err := yaml.Marshal(h)
	if err != nil {
		return "", err
	}
	if _, err := config.ParseHost(".", raw); err != nil {
		return "", err
	}
	return string(raw), nil
}
