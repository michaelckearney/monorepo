package backend

import (
	"errors"
	"testing"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/projects/harbor/backend/engine"
)

func setting(t *testing.T, p *Preferences, key string) string {
	t.Helper()
	var v string
	p.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v
}

const tokens = `{"light":{"primary":"red"},"dark":{"primary":"pink"}}`

func TestHandsOverTheThemesItKept(t *testing.T) {
	p := &Preferences{db: desktop.TestDB(t)}
	if a, err := p.OldThemes(); err != nil || a.Theme != "" || a.Mode != "" || len(a.Themes) != 0 {
		t.Fatalf("with none kept: %+v, %v", a, err)
	}
	p.set("theme", "Mine")
	p.set("mode", "dark")
	if _, err := p.db.Exec(`INSERT INTO themes (name, tokens) VALUES ('Mine', ?)`, tokens); err != nil {
		t.Fatal(err)
	}
	a, err := p.OldThemes()
	if err != nil {
		t.Fatal(err)
	}
	if a.Theme != "Mine" || a.Mode != "dark" || len(a.Themes) != 1 || a.Themes[0].Name != "Mine" || a.Themes[0].Dark["primary"] != "pink" {
		t.Fatalf("kept: %+v", a)
	}
	if err := p.ForgetThemes(); err != nil {
		t.Fatal(err)
	}
	if a, _ := p.OldThemes(); a.Theme != "" || a.Mode != "" || len(a.Themes) != 0 {
		t.Fatalf("after forgetting: %+v", a)
	}
}

func TestChecksPanel(t *testing.T) {
	p := &Preferences{db: desktop.TestDB(t)}
	if p.SetPanel("footer", 300, false) == nil || p.SetPanel("agent", 0, true) == nil {
		t.Error("took a panel that is not one")
	}
	if err := p.SetPanel("agent", 480, true); err != nil {
		t.Fatal(err)
	}
	if err := p.OpenedDashboard(7); err != nil {
		t.Fatal(err)
	}
	if setting(t, p, "agent_panel") != `{"collapsed":true,"width":480}` || setting(t, p, "last_dashboard") != "7" {
		t.Error("did not save panel and dashboard")
	}
}

func TestNotesWhichSignInsAreNeeded(t *testing.T) {
	tools := &Tools{db: desktop.TestDB(t)}
	rows := func() (n int) {
		tools.db.QueryRow(`SELECT count(*) FROM sign_ins_needed`).Scan(&n)
		return n
	}
	tools.note("bank", "", &engine.SignInNeeded{Service: "bank", Heading: "Sign in to Bank", Message: "sign in to Bank first"})
	tools.note("bank", "transfer", &engine.SignInNeeded{Service: "bank", Tool: "transfer", Heading: "Confirm", Message: "confirm"})
	tools.note("bank", "list", errors.New("the page changed"))
	if rows() != 2 {
		t.Fatalf("%d rows after two sign-ins needed", rows())
	}
	// Getting through list passes the service's login, not transfer's.
	tools.note("bank", "list", nil)
	var tool string
	tools.db.QueryRow(`SELECT tool FROM sign_ins_needed`).Scan(&tool)
	if rows() != 1 || tool != "transfer" {
		t.Errorf("after a call got through: %d rows, %q", rows(), tool)
	}
}
