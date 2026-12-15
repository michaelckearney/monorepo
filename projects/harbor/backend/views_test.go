package backend

import (
	"context"
	"testing"

	desktop "github.com/michaelckearney/monorepo/framework"
)

func TestViewsRead(t *testing.T) {
	db := desktop.TestDB(t)
	v := &Views{db: db}
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO dashboards (name, source) VALUES ('Home', '')`); err != nil {
		t.Fatal(err)
	}
	rows, err := v.Dashboards(ctx)
	if err != nil || len(rows) != 1 || rows[0]["name"] != "Home" {
		t.Fatalf("dashboards: %v %v", rows, err)
	}
	// Every view's query runs on the schema.
	for name, f := range map[string]func() ([]desktop.Row, error){
		"Services":         func() ([]desktop.Row, error) { return v.Services(ctx) },
		"ServiceDetails":   func() ([]desktop.Row, error) { return v.ServiceDetails(ctx) },
		"Service":          func() ([]desktop.Row, error) { return v.Service(ctx, 1) },
		"Source":           func() ([]desktop.Row, error) { return v.Source(ctx, "dashboard", 1) },
		"Icons":            func() ([]desktop.Row, error) { return v.Icons(ctx) },
		"Dashboard":        func() ([]desktop.Row, error) { return v.Dashboard(ctx, 1) },
		"LastDashboard":    func() ([]desktop.Row, error) { return v.LastDashboard(ctx) },
		"LiveView":         func() ([]desktop.Row, error) { return v.LiveView(ctx) },
		"Chats":            func() ([]desktop.Row, error) { return v.Chats(ctx) },
		"Chat":             func() ([]desktop.Row, error) { return v.Chat(ctx, "x") },
		"Messages":         func() ([]desktop.Row, error) { return v.Messages(ctx, "x") },
		"Provider":         func() ([]desktop.Row, error) { return v.Provider(ctx) },
		"ProviderSettings": func() ([]desktop.Row, error) { return v.ProviderSettings(ctx) },
		"Logins":           func() ([]desktop.Row, error) { return v.Logins(ctx) },
		"Passkeys":         func() ([]desktop.Row, error) { return v.Passkeys(ctx) },
	} {
		if _, err := f(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := v.Source(ctx, "note", 1); err == nil {
		t.Error("read a document that is neither a service nor a dashboard")
	}
}
