package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Preferences are how you like the app's window: the theme in use, whether
// it is light, dark or the system's, and the themes you added. They are
// kept in preferences.json in the app's data folder; the built-in themes
// are the frontend's (@ui/themes).
type Preferences struct {
	path string
	mu   sync.Mutex
}

// Look is what Preferences keep. A theme's Tokens are JSON: {"light":
// {...}, "dark": {...}}, CSS variables by name without the dashes.
type Look struct {
	Mode   string       `json:"mode"`
	Theme  string       `json:"theme"`
	Themes []SavedTheme `json:"themes"`
}

// SavedTheme is a theme of yours.
type SavedTheme struct {
	Name   string `json:"name"`
	Tokens string `json:"tokens"`
}

func newPreferences(dir string) *Preferences {
	return &Preferences{path: filepath.Join(dir, "preferences.json")}
}

func (p *Preferences) read() (Look, error) {
	l := Look{Mode: "system", Themes: []SavedTheme{}}
	b, err := os.ReadFile(p.path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return l, fmt.Errorf("%s: %w", p.path, err)
	}
	if l.Themes == nil {
		l.Themes = []SavedTheme{}
	}
	return l, nil
}

func (p *Preferences) write(l Look) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return err
	}
	tmp := p.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

func (p *Preferences) change(f func(*Look) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	l, err := p.read()
	if err != nil {
		return err
	}
	if err := f(&l); err != nil {
		return err
	}
	return p.write(l)
}

// Look is the theme in use, the mode, and your themes.
func (p *Preferences) Look() (Look, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.read()
}

// SetMode sets whether the window is light, dark, or follows the system.
func (p *Preferences) SetMode(mode string) error {
	switch mode {
	case "light", "dark", "system":
		return p.change(func(l *Look) error { l.Mode = mode; return nil })
	}
	return fmt.Errorf("the mode is light, dark, or system, not %q", mode)
}

// UseTheme makes the named theme, built-in or yours, the one in use.
func (p *Preferences) UseTheme(name string) error {
	return p.change(func(l *Look) error { l.Theme = name; return nil })
}

// SaveTheme saves a theme of yours, and uses it. original is the theme you
// are changing, or "" when adding one. It is an error if the name belongs
// to another theme of yours.
func (p *Preferences) SaveTheme(original, name, tokens string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("a theme needs a name")
	}
	var t struct{ Light, Dark map[string]string }
	if err := json.Unmarshal([]byte(tokens), &t); err != nil {
		return fmt.Errorf("the theme's colours are not JSON: %w", err)
	}
	if len(t.Light) == 0 || len(t.Dark) == 0 {
		return errors.New("a theme has light and dark colours")
	}
	return p.change(func(l *Look) error {
		var kept []SavedTheme
		for _, s := range l.Themes {
			if s.Name == name && name != original {
				return errors.New("A theme with this name exists.")
			}
			if s.Name != original && s.Name != name {
				kept = append(kept, s)
			}
		}
		l.Themes = append(kept, SavedTheme{Name: name, Tokens: tokens})
		l.Theme = name
		return nil
	})
}

// DeleteTheme deletes a theme of yours. If it was in use, the default is.
func (p *Preferences) DeleteTheme(name string) error {
	return p.change(func(l *Look) error {
		var kept []SavedTheme
		for _, s := range l.Themes {
			if s.Name != name {
				kept = append(kept, s)
			}
		}
		l.Themes = kept
		if l.Theme == name {
			l.Theme = ""
		}
		return nil
	})
}
