package browser

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/michaelckearney/monorepo/framework/browser/securitykey"
	"github.com/michaelckearney/monorepo/framework/internal/server"
	"github.com/michaelckearney/monorepo/framework/internal/services"
)

// The backend of useTab and LiveView, in the frontend's @desktop module. The
// frontend calls Tabs by name, so its package path, type, and method names
// are part of the contract with that module. Frames and changes to a tab go
// to the frontend as the server's events, so no call stays open.

func init() {
	services.Add(application.NewService(live))
	// The security keys the desktop app relays from the computer you use a
	// remote server from.
	server.Handle("GET /desktop/keys", securitykey.Relay())
}

// live is the service.
var live = &Tabs{}

// The events the frontend listens for.
const (
	tabEvent    = "desktop:browser:tab"
	frameEvent  = "desktop:browser:frame"
	cursorEvent = "desktop:browser:cursor"
	menuEvent   = "desktop:browser:menu"
	copyEvent   = "desktop:browser:copy"
)

// The largest scale LiveView draws a page at: a Retina screen's. More would
// only make each frame bigger.
const maxScale = 2

// registry is every open tab of every browser, by ID, for the frontend.
var registry sync.Map

// register lists t for the frontend until it closes.
func register(t *Tab) {
	registry.Store(t.ID(), t)
	go func() {
		<-t.Done()
		registry.CompareAndDelete(t.ID(), t)
	}()
}

func lookup(id string) (*Tab, error) {
	if t, ok := registry.Load(id); ok {
		return t.(*Tab), nil
	}
	return nil, errors.New("the tab is closed")
}

// TabState is a tab as useTab has it.
type TabState struct {
	ID string `json:"id"`
	State
	// Opened are the IDs of the tabs it opened, oldest first.
	Opened []string `json:"opened"`
	Closed bool     `json:"closed"`
}

func stateOf(t *Tab) TabState {
	s := TabState{ID: t.ID(), State: t.State(), Opened: []string{}}
	for _, o := range t.Opened() {
		s.Opened = append(s.Opened, o.ID())
	}
	select {
	case <-t.Done():
		s.Closed = true
	default:
	}
	return s
}

// FrameEvent is a frame of the tab LiveView shows.
type FrameEvent struct {
	Tab string `json:"tab"`
	Frame
}

// Tabs lets the frontend follow and use the browser's tabs.
type Tabs struct {
	mu sync.Mutex
	// watching counts the frontend's watchers of each tab, by ID, and
	// stops sending its changes when the last one goes.
	watching map[string]*watch
	// shown is the tab LiveView streams; stopShown stops it, and
	// shownDone is closed once it has stopped, and the tab is back to its
	// own size.
	shown     string
	stopShown context.CancelFunc
	shownDone chan struct{}
	// cursor is the one the shown tab last sent, and menu what is under
	// its last right-click, for OpenMenu.
	cursor string
	menu   *PageMenu
}

type watch struct {
	count int
	stop  context.CancelFunc
}

// Watch returns the tab's state, and sends each change to it as an event
// until Unwatch. A closed tab says so.
func (s *Tabs) Watch(id string) TabState {
	t, err := lookup(id)
	if err != nil {
		return TabState{ID: id, Opened: []string{}, Closed: true}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watching == nil {
		s.watching = map[string]*watch{}
	}
	if w := s.watching[id]; w != nil {
		w.count++
		return stateOf(t)
	}
	ctx, stop := context.WithCancel(context.Background())
	s.watching[id] = &watch{count: 1, stop: stop}
	changed := t.Changed()
	go func() {
		for {
			select {
			case <-changed:
			case <-ctx.Done():
				return
			}
			changed = t.Changed()
			server.Emit(tabEvent, stateOf(t))
			select {
			case <-t.Done():
				return
			default:
			}
		}
	}()
	return stateOf(t)
}

// Unwatch ends one Watch of the tab.
func (s *Tabs) Unwatch(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.watching[id]
	if w == nil {
		return
	}
	if w.count--; w.count == 0 {
		w.stop()
		delete(s.watching, id)
	}
}

// Show streams the tab as events, laid out at width by height CSS pixels and
// drawn at scale, until Hide, or Show of another tab: headless Chromium
// paints only one tab at a time.
func (s *Tabs) Show(id string, width, height, scale float64) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	if width < 1 || height < 1 {
		return errors.New("LiveView has no size to show the tab at")
	}
	scale = min(max(scale, 1), maxScale)
	s.mu.Lock()
	defer s.mu.Unlock()
	// The last one's ending puts its tab back to its own size, which would
	// undo this one's size if it came after: as when LiveView is resized.
	s.stop()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.shown, s.stopShown, s.shownDone = id, stop, done
	s.cursor, s.menu = "", nil
	go func() {
		defer close(done)
		_ = t.screencast(ctx, width, height, scale, func(f Frame) {
			// Only the newest frame a page has not been sent yet goes: a
			// slow connection skips frames rather than falls behind.
			server.EmitLatest(frameEvent+":"+id, frameEvent, FrameEvent{Tab: id, Frame: f})
		})
	}()
	return nil
}

// Hide stops streaming the tab, if it is the one shown.
func (s *Tabs) Hide(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == id {
		s.stop()
	}
}

// stop stops the tab shown, if any, and waits for it. The page gets back
// the focus Focus took, for whatever uses the tab next. s.mu is held.
func (s *Tabs) stop() {
	if s.stopShown == nil {
		return
	}
	s.stopShown()
	<-s.shownDone
	if t, err := lookup(s.shown); err == nil {
		go func() {
			ctx, cancel := context.WithTimeout(t.ctx, 2*time.Second)
			defer cancel()
			_ = t.setFocused(ctx, true)
		}()
	}
	s.shown, s.stopShown, s.shownDone = "", nil, nil
	s.cursor, s.menu = "", nil
}

// CursorEvent is the cursor the mouse has over the tab LiveView shows: a
// CSS cursor, such as pointer or text.
type CursorEvent struct {
	Tab    string `json:"tab"`
	Cursor string `json:"cursor"`
}

// CopyEvent is text the shown tab copied, for the page to put on your
// clipboard.
type CopyEvent struct {
	Tab  string `json:"tab"`
	Text string `json:"text"`
}

// heard takes what the shown tab's script says (live.go): a cursor, a copy,
// or a right-click goes to LiveView, which shows the cursor, puts the text
// on your clipboard, or opens the menu where you clicked. A tab not shown
// is not yours to use, so what it says goes nowhere: a page the app drives
// does not write to your clipboard.
func (s *Tabs) heard(t *Tab, c liveCall) {
	s.mu.Lock()
	if s.shown != t.ID() {
		s.mu.Unlock()
		return
	}
	cursorChanged := c.Cursor != nil && *c.Cursor != s.cursor
	if cursorChanged {
		s.cursor = *c.Cursor
	}
	if c.Menu != nil {
		s.menu = c.Menu
	}
	s.mu.Unlock()
	switch {
	case cursorChanged:
		server.Emit(cursorEvent, CursorEvent{Tab: t.ID(), Cursor: *c.Cursor})
	case c.Copy != nil:
		server.Emit(copyEvent, CopyEvent{Tab: t.ID(), Text: *c.Copy})
	case c.Menu != nil:
		server.Emit(menuEvent, t.ID())
	}
}

// Focus tells the tab whether you are using it: LiveView's says when it
// gets your keys, and when they go elsewhere in the app.
func (s *Tabs) Focus(ctx context.Context, id string, focused bool) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	return t.setFocused(ctx, focused)
}

// MenuItem is one item of the menu for a right-click on a tab: what a
// browser offers there. An empty Label is a separator. Text is what Copy
// puts on your clipboard; Paste is the page's to read from it.
type MenuItem struct {
	Label   string `json:"label"`
	Action  string `json:"action"`
	Enabled bool   `json:"enabled"`
	Text    string `json:"text,omitempty"`
}

// Menu is the menu for the tab's last right-click: for a link, selected
// text, a field, or the page. LiveView opens it, natively, where you
// clicked, and the item you choose is the page's to do: a copy or a paste
// itself, with your clipboard, and anything else with MenuAction.
func (s *Tabs) Menu(id string) ([]MenuItem, error) {
	t, err := lookup(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	m := s.menu
	s.mu.Unlock()
	if m == nil {
		return []MenuItem{}, nil
	}
	var items []MenuItem
	if m.Link != "" {
		items = append(items, MenuItem{Label: "Copy Link Address", Action: "copy", Enabled: true, Text: m.Link}, MenuItem{})
	}
	switch {
	case m.Editable:
		items = append(items,
			MenuItem{Label: "Cut", Action: "cut", Enabled: m.Selection != "", Text: m.Selection},
			MenuItem{Label: "Copy", Action: "copy", Enabled: m.Selection != "", Text: m.Selection},
			MenuItem{Label: "Paste", Action: "paste", Enabled: true},
			MenuItem{},
			MenuItem{Label: "Select All", Action: "selectAll", Enabled: true})
	case m.Selection != "":
		items = append(items, MenuItem{Label: "Copy", Action: "copy", Enabled: true, Text: m.Selection})
	case m.Link == "":
		state := t.State()
		items = append(items,
			MenuItem{Label: "Back", Action: "back", Enabled: state.CanGoBack},
			MenuItem{Label: "Forward", Action: "forward", Enabled: state.CanGoForward},
			MenuItem{Label: "Reload", Action: "reload", Enabled: true})
	}
	return items, nil
}

// MenuAction does what a menu item chose, other than a copy or a paste:
// cut deletes the selection the page copied, selectAll, back, forward, and
// reload.
func (s *Tabs) MenuAction(ctx context.Context, id, action string) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, inputPatience)
	defer cancel()
	switch action {
	case "cut":
		return t.send(ctx, keyPress("Backspace", "Backspace", 8, 0, nil)...)
	case "selectAll":
		return t.send(ctx, keyPress("a", "KeyA", 65, metaKey, []string{"selectAll"})...)
	case "back":
		return t.Back(ctx)
	case "forward":
		return t.Forward(ctx)
	case "reload":
		return t.Reload(ctx)
	}
	return errors.New("there is no menu action " + action)
}

// metaKey is Command's bit in InputEvent.Modifiers.
const metaKey = 4

// keyPress is a key pressed and let go.
func keyPress(key, code string, keyCode, modifiers int64, commands []string) []InputEvent {
	return []InputEvent{
		{Kind: "key", Type: "rawKeyDown", Key: key, Code: code, KeyCode: keyCode, Modifiers: modifiers, Commands: commands},
		{Kind: "key", Type: "keyUp", Key: key, Code: code, KeyCode: keyCode, Modifiers: modifiers},
	}
}

// Input sends your mouse, key, or pasted text to the tab.
func (s *Tabs) Input(ctx context.Context, id string, ev InputEvent) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	return t.Input(ctx, ev)
}

// Navigate starts loading url in the tab, as an address bar does.
func (s *Tabs) Navigate(ctx context.Context, id, url string) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	return t.start(ctx, url)
}

// Back goes back a page.
func (s *Tabs) Back(ctx context.Context, id string) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	return t.Back(ctx)
}

// Forward goes forward a page.
func (s *Tabs) Forward(ctx context.Context, id string) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	return t.Forward(ctx)
}

// Reload loads the page again.
func (s *Tabs) Reload(ctx context.Context, id string) error {
	t, err := lookup(id)
	if err != nil {
		return err
	}
	return t.Reload(ctx)
}

// Close closes the tab.
func (s *Tabs) Close(id string) {
	if t, err := lookup(id); err == nil {
		t.Close()
	}
}
