package shell

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Appearance is the theme and mode the desktop app wears, and the themes you
// added. The desktop app keeps them, not a server, so they follow you from
// server to server, and a shared server doesn't collect everyone's themes.
// The built-in themes are @ui's, in the page; Theme names one of them or
// one of Themes, and "" is the default.
type Appearance struct {
	Theme  string       `json:"theme"`
	Mode   string       `json:"mode"`
	Themes []SavedTheme `json:"themes"`
}

// SavedTheme is a theme you added: its colours, light and dark, by the CSS
// variable's name without the dashes.
type SavedTheme struct {
	Name  string            `json:"name"`
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
}

// appearance keeps Appearance in the shell's data folder, in
// appearance.json.
type appearance struct {
	path string

	mu sync.Mutex
	a  Appearance
	// set is whether the file exists: an app's themes from before the
	// desktop app kept them are adopted only into an appearance never set.
	set bool
}

func loadAppearance(dir string) *appearance {
	p := &appearance{path: filepath.Join(dir, "appearance.json")}
	if b, err := os.ReadFile(p.path); err == nil {
		p.set = json.Unmarshal(b, &p.a) == nil
	}
	return p
}

func (p *appearance) get() Appearance {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.copy()
}

func (p *appearance) copy() Appearance {
	a := p.a
	if a.Mode == "" {
		a.Mode = "system"
	}
	a.Themes = append([]SavedTheme{}, p.a.Themes...)
	return a
}

// change changes the appearance with fn, and saves it if fn succeeds.
func (p *appearance) change(fn func(a *Appearance) error) (Appearance, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.copy()
	if err := fn(&next); err != nil {
		return p.copy(), err
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return p.copy(), err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return p.copy(), err
	}
	tmp := p.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return p.copy(), err
	}
	if err := os.Rename(tmp, p.path); err != nil {
		return p.copy(), err
	}
	p.a, p.set = next, true
	return p.copy(), nil
}

func (a *Appearance) find(name string) int {
	for i, t := range a.Themes {
		if t.Name == name {
			return i
		}
	}
	return -1
}

// setMode sets whether the window is light, dark, or follows the system.
func (p *appearance) setMode(mode string) (Appearance, error) {
	return p.change(func(a *Appearance) error {
		switch mode {
		case "light", "dark", "system":
			a.Mode = mode
			return nil
		}
		return fmt.Errorf("the mode is light, dark, or system, not %q", mode)
	})
}

// use makes the named theme, built-in or yours, the one in use.
func (p *appearance) use(name string) (Appearance, error) {
	return p.change(func(a *Appearance) error {
		a.Theme = name
		return nil
	})
}

// save saves a theme of yours, and uses it. original is the theme you are
// changing, or "" when adding one; renaming it keeps its place.
func (p *appearance) save(original string, t SavedTheme) (Appearance, error) {
	return p.change(func(a *Appearance) error {
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" {
			return errors.New("a theme needs a name")
		}
		if len(t.Light) == 0 || len(t.Dark) == 0 {
			return errors.New("a theme has light and dark colours")
		}
		if t.Name != original && a.find(t.Name) >= 0 {
			return errors.New("A theme with this name exists.")
		}
		if i := a.find(original); original != "" && i >= 0 {
			a.Themes[i] = t
		} else {
			a.Themes = append(a.Themes, t)
		}
		a.Theme = t.Name
		return nil
	})
}

// remove deletes a theme of yours. If it was in use, the default is.
func (p *appearance) remove(name string) (Appearance, error) {
	return p.change(func(a *Appearance) error {
		if i := a.find(name); i >= 0 {
			a.Themes = append(a.Themes[:i], a.Themes[i+1:]...)
		}
		if a.Theme == name {
			a.Theme = ""
		}
		return nil
	})
}

// adopt takes the themes an app kept itself before the desktop app kept
// them, the first time any are offered. After that it changes nothing, so
// a page can offer them each time it loads until the app forgets them.
func (p *appearance) adopt(from Appearance) (Appearance, error) {
	p.mu.Lock()
	set := p.set
	p.mu.Unlock()
	if set {
		return p.get(), nil
	}
	return p.change(func(a *Appearance) error {
		for _, t := range from.Themes {
			if t.Name != "" && len(t.Light) > 0 && len(t.Dark) > 0 && a.find(t.Name) < 0 {
				a.Themes = append(a.Themes, t)
			}
		}
		a.Theme = from.Theme
		switch from.Mode {
		case "light", "dark", "system":
			a.Mode = from.Mode
		}
		return nil
	})
}
