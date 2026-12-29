package fixture

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/builtin"
	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// The live story uses one mock agent and takes minutes. Give Done a
// previous request with sample session records spanning agents and days.
func seedHistory(ctx context.Context, db *sql.DB, p *builtin.Platform) error {
	issue, err := p.CreateIssue(ctx, "Check the default greeting", "What happens when NAME is unset?", nil)
	if err != nil {
		return err
	}
	if err := p.CloseIssue(ctx, issue.Number); err != nil {
		return err
	}
	item := server.Item{Issue: issue.Number, IssueURL: issue.URL, Title: issue.Title, Origin: "you", State: "closed"}
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	if _, err := db.Exec("INSERT INTO items (issue, data) VALUES (?, ?)", item.Issue, string(data)); err != nil {
		return err
	}
	at := time.Date(2025, time.March, 10, 19, 49, 0, 0, time.UTC)
	event := func(actor, text, session string) error {
		_, err := db.Exec("INSERT INTO audit (time, actor, platform, item, text, link, session) VALUES (?, ?, '', ?, ?, '', ?)",
			at.Format(time.RFC3339), actor, item.Issue, text, session)
		return err
	}
	if err := event("you", "commented: "+issue.Body, ""); err != nil {
		return err
	}
	at = at.Add(time.Minute)
	if err := event("chat", "commented: I’ll check the **default greeting**.", ""); err != nil {
		return err
	}
	at = time.Date(2025, time.March, 11, 16, 50, 0, 0, time.UTC)
	for _, s := range []struct{ agent, actor, bot, tool, input, prompt, answer string }{
		{"claude-code", "impl", "implementer", "Read", `{"file_path":"README.md"}`, "Check the documented greeting.", "The README says **Hello, World!**"},
		{"codex", "impl", "implementer", "exec_command", `{"cmd":"./hello"}`, "Run hello without NAME.", "The program prints **Hello, World!**"},
		{"opencode", "coord", "coordinator", "read", `{"filePath":"README.md"}`, "Compare the output with the README.", "Both say **Hello, World!**"},
	} {
		d := api.Detail{
			Session: "sample-" + s.agent, Bot: s.bot, Agent: s.agent, Prompt: s.prompt, Result: "ok", Provider: 2,
			Calls: [][2]string{{"read", issue.Title}},
			Turns: []api.Turn{
				{Role: "agent", Tool: s.tool, Input: s.input, Time: at},
				{Role: "tool", Output: "Hello, World!", Time: at},
				{Role: "agent", Text: s.answer, Time: at},
			},
		}
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err := db.Exec("INSERT INTO sessions (id, data) VALUES (?, ?)", d.Session, string(raw)); err != nil {
			return err
		}
		if err := event(s.actor, "session on "+s.agent+": ok", d.Session); err != nil {
			return err
		}
		at = at.Add(time.Minute)
	}
	return event("you", "closed the issue", "")
}
