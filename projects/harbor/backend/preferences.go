package backend

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// Preferences are where you left Harbor's window. The frontend reads them
// from settings with live queries. Your themes are the desktop app's: the
// ones Harbor kept before are handed over (OldThemes, ForgetThemes).
type Preferences struct {
	db *sql.DB
}

func (p *Preferences) set(key, value string) error {
	_, err := p.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// OldAppearance is the theme, mode, and themes Harbor kept in its database
// before the desktop app kept them, as the desktop app takes them.
type OldAppearance struct {
	Theme  string     `json:"theme"`
	Mode   string     `json:"mode"`
	Themes []OldTheme `json:"themes"`
}

// OldTheme is a theme you added, from the themes table.
type OldTheme struct {
	Name  string            `json:"name"`
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
}

// OldThemes is what Harbor kept of its appearance before the desktop app
// kept it, for the page to hand to the desktop app. It is empty once
// ForgetThemes has run.
func (p *Preferences) OldThemes() (OldAppearance, error) {
	a := OldAppearance{Themes: []OldTheme{}}
	a.Theme, a.Mode = p.get("theme"), p.get("mode")
	rows, err := p.db.Query(`SELECT name, tokens FROM themes ORDER BY name`)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var t OldTheme
		var tokens string
		if err := rows.Scan(&t.Name, &tokens); err != nil {
			return a, err
		}
		if err := json.Unmarshal([]byte(tokens), &t); err != nil {
			return a, fmt.Errorf("the theme %s: %w", t.Name, err)
		}
		a.Themes = append(a.Themes, t)
	}
	return a, rows.Err()
}

// ForgetThemes deletes the appearance Harbor kept, once the desktop app has
// taken it.
func (p *Preferences) ForgetThemes() error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM themes`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key IN ('theme', 'mode')`); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Preferences) get(key string) string {
	var v string
	p.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v
}

// OpenedDashboard remembers the dashboard you opened, which the window
// opens to next time.
func (p *Preferences) OpenedDashboard(id int64) error { return p.set("last_dashboard", fmt.Sprint(id)) }

// SetPanel sets how wide a side panel of the window is, in pixels, and
// whether it is collapsed to a strip, which keeps its width for when it opens
// again. The panels are the sidebar and the agent.
func (p *Preferences) SetPanel(side string, width int, collapsed bool) error {
	if side != "sidebar" && side != "agent" {
		return fmt.Errorf("the panels are the sidebar and the agent, not %q", side)
	}
	if width <= 0 {
		return fmt.Errorf("a panel is wider than %d pixels", width)
	}
	value, err := json.Marshal(map[string]any{"width": width, "collapsed": collapsed})
	if err != nil {
		return err
	}
	return p.set(side+"_panel", string(value))
}
