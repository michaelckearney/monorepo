package backend

import (
	"context"
	"database/sql"
	"fmt"

	desktop "github.com/michaelckearney/monorepo/framework"
)

// Views are what Harbor's pages show from its database. A page watches each
// with useLive, and gets its new rows whenever a table it reads changes.
type Views struct {
	db *sql.DB
}

func (v *Views) rows(ctx context.Context, query string, args ...any) ([]desktop.Row, error) {
	return desktop.Query[desktop.Row](ctx, v.db, query, args...)
}

// Services is every service, with a row for each sign-in Harbor last found
// it needs from you.
func (v *Views) Services(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `
		SELECT s.id, s.name, coalesce(json_extract(s.manifest, '$.title'), s.name) AS title,
			coalesce(json_extract(s.manifest, '$.url'), '') AS url, coalesce(s.manifest_error, '') AS error, n.tool, n.heading
		FROM services s LEFT JOIN sign_ins_needed n ON n.service = s.name
		ORDER BY title COLLATE NOCASE, n.tool`)
}

// ServiceDetails is each service's name, how many tools it has, and what
// it says it is.
func (v *Views) ServiceDetails(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `
		SELECT name, json_array_length(manifest, '$.tools') AS tools,
			coalesce(json_extract(manifest, '$.description'), '') AS description
		FROM services`)
}

// Service is one service's manifest, or why Harbor could not read it.
func (v *Views) Service(ctx context.Context, id int64) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT name, manifest, manifest_error AS error FROM services WHERE id = ?`, id)
}

// Source is a service's or a dashboard's name and source, for its editor.
func (v *Views) Source(ctx context.Context, kind string, id int64) ([]desktop.Row, error) {
	switch kind {
	case "service":
		return v.rows(ctx, `SELECT name, source FROM services WHERE id = ?`, id)
	case "dashboard":
		return v.rows(ctx, `SELECT name, source FROM dashboards WHERE id = ?`, id)
	}
	return nil, fmt.Errorf("a document is a service or a dashboard, not %q", kind)
}

// Icons is every service icon Harbor found, by its site's origin.
func (v *Views) Icons(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `
		SELECT origin, mime_type, bytes, dark_mime_type, dark_bytes FROM service_icons
		WHERE status = 'ok' AND bytes IS NOT NULL`)
}

// Dashboards is every dashboard, marked when a service it used last time
// needs you to sign in.
func (v *Views) Dashboards(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `
		SELECT d.id, d.name, EXISTS (
			SELECT 1 FROM dashboard_services s JOIN sign_ins_needed n ON n.service = s.service
			WHERE s.dashboard_id = d.id) AS needs
		FROM dashboards d ORDER BY d.name COLLATE NOCASE`)
}

// Dashboard is one dashboard's name and when it last changed.
func (v *Views) Dashboard(ctx context.Context, id int64) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT name, updated_at FROM dashboards WHERE id = ?`, id)
}

// LastDashboard is the dashboard you opened last, which the window opens to.
func (v *Views) LastDashboard(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT value FROM settings WHERE key = 'last_dashboard'`)
}

// LiveView is the live view of a service's tab that shows over the page,
// the oldest first, until it ends.
func (v *Views) LiveView(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT service, tab, heading, browse, prompt FROM live_views ORDER BY started LIMIT 1`)
}

// Chats is the 30 chats changed last.
func (v *Views) Chats(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT id, title FROM chats ORDER BY updated_at DESC LIMIT 30`)
}

// Chat is one chat: its title, whether the agent is working, and the
// message you have not sent yet.
func (v *Views) Chat(ctx context.Context, id string) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT title, working, draft, error FROM chats WHERE id = ?`, id)
}

// Messages is a chat's messages, in order.
func (v *Views) Messages(ctx context.Context, chat string) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT seq, role, parts FROM messages WHERE chat_id = ? ORDER BY seq`, chat)
}

// Provider is the provider in use.
func (v *Views) Provider(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT value FROM settings WHERE key = 'provider'`)
}

// ProviderSettings is every provider's settings.
func (v *Views) ProviderSettings(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT provider, key, value FROM provider_settings`)
}

// Logins is every login Harbor keeps for you.
func (v *Views) Logins(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT origin, username, password, totp_secret FROM logins ORDER BY origin`)
}

// Passkeys is every passkey Harbor keeps for you.
func (v *Views) Passkeys(ctx context.Context) ([]desktop.Row, error) {
	return v.rows(ctx, `SELECT id, rp_id, user_name, auto FROM passkeys ORDER BY rp_id, created`)
}
