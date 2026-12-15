package shell

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Layout is how you left the window: its size and place, and each side
// panel's width, by the panel's name. The desktop app keeps it, not a
// server, so it is the same on every server.
type Layout struct {
	Window *Frame           `json:"window,omitempty"`
	Panels map[string]Panel `json:"panels"`
}

// Frame is the window's size and place on the screen.
type Frame struct {
	X, Y, Width, Height int
}

// Panel is a side panel's width, in pixels, and whether it is collapsed to
// a strip, which keeps its width for when it opens again.
type Panel struct {
	Width     int  `json:"width"`
	Collapsed bool `json:"collapsed"`
}

// layout keeps Layout in the shell's data folder, in layout.json.
type layout struct {
	path string
	mu   sync.Mutex
	l    Layout
}

func loadLayout(dir string) *layout {
	p := &layout{path: filepath.Join(dir, "layout.json"), l: Layout{Panels: map[string]Panel{}}}
	if b, err := os.ReadFile(p.path); err == nil {
		json.Unmarshal(b, &p.l)
	}
	if p.l.Panels == nil {
		p.l.Panels = map[string]Panel{}
	}
	return p
}

func (p *layout) get() Layout {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.l
	l.Panels = make(map[string]Panel, len(p.l.Panels))
	for k, v := range p.l.Panels {
		l.Panels[k] = v
	}
	return l
}

func (p *layout) change(fn func(l *Layout)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.l)
	b, err := json.MarshalIndent(p.l, "", "  ")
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

// layoutOp is the page's side panels: with no name, every panel; with a
// name and a panel, saves it.
func (s *shell) layoutOp(args json.RawMessage) (any, error) {
	var a struct {
		Name  string
		Panel *Panel
	}
	json.Unmarshal(args, &a)
	if a.Panel == nil {
		return s.layout.get().Panels, nil
	}
	if a.Name == "" {
		return nil, errors.New("a panel needs a name")
	}
	if a.Panel.Width <= 0 {
		return nil, errors.New("a panel is wider than 0 pixels")
	}
	return nil, s.layout.change(func(l *Layout) { l.Panels[a.Name] = *a.Panel })
}

// keepFrame puts the window where you left it, and remembers where it is
// each time you move or resize it.
func (s *shell) keepFrame(w *application.WebviewWindow) {
	if f := s.layout.get().Window; f != nil && f.Width > 0 && f.Height > 0 {
		w.SetSize(f.Width, f.Height)
		w.SetPosition(f.X, f.Y)
	}
	save := func(*application.WindowEvent) {
		if w.IsMinimised() || w.IsFullscreen() {
			return
		}
		x, y := w.Position()
		width, height := w.Size()
		s.layout.change(func(l *Layout) { l.Window = &Frame{X: x, Y: y, Width: width, Height: height} })
	}
	w.OnWindowEvent(events.Common.WindowDidMove, save)
	w.OnWindowEvent(events.Common.WindowDidResize, save)
}
