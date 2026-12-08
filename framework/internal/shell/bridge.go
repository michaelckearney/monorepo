package shell

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/feature"
	"github.com/michaelckearney/monorepo/framework/internal/server"
)

// A bridge message, as the page posts it.
type message struct {
	Bridge int             `json:"bridge"`
	Secret string          `json:"secret"`
	ID     string          `json:"id"`
	Cap    string          `json:"cap"`
	Args   json.RawMessage `json:"args"`
}

// capabilities are what a server's page may ask for. The shell's own page
// has these and its own.
var capabilities = []string{"openURL", "menu", "contextMenu", "clipboard", "pickFiles", "saveFile", "notify"}

// message takes what a page posts. A page says hello when it loads, and the
// shell gives it a secret, new for each page the shell loads, by running
// code in it, which reaches only the page itself, never an iframe in it. Every message after that must carry
// the secret. Only the shell's own page, and the page of the server it is
// showing, get one.
func (s *shell) message(w application.Window, raw string, origin *application.OriginInfo) {
	var m message
	if json.Unmarshal([]byte(raw), &m) != nil || m.Bridge != 1 {
		return
	}
	from := ""
	if origin != nil {
		from = origin.Origin
	}
	if m.Cap == "hello" {
		s.hello(from)
		return
	}
	s.mu.Lock()
	ok := s.secret != "" && m.Secret == s.secret
	own := s.own
	s.mu.Unlock()
	if !ok {
		return
	}
	go func() {
		v, err := s.do(own, m)
		s.reply(m.ID, v, err)
	}()
}

func (s *shell) hello(origin string) {
	own := shellOrigin(origin)
	s.mu.Lock()
	allowed := own
	if !own {
		switch {
		case s.shown.ID == Local && s.localURL != "":
			allowed = originOf(origin) == originOf(s.localURL)
		case s.shown.URL != "":
			allowed = originOf(origin) == originOf(s.shown.URL)
		}
	}
	if !allowed {
		s.mu.Unlock()
		return
	}
	// The page keeps its secret until the shell loads another: a second
	// hello, as when the page reloads, gets the same one. On Linux, Wails
	// gives an iframe's messages the page's own address, so an iframe's
	// hello passes the check above; a new secret for it would cut off the
	// page's calls in flight, though the iframe never sees it.
	if s.secret == "" || s.own != own {
		s.secret = server.NewToken()
	}
	s.own = own
	secret := s.secret
	name := s.shown.Name
	update := s.update
	s.mu.Unlock()
	caps := append(append([]string{}, capabilities...), appFeatures()...)
	if own {
		caps = append(caps, "shell")
	}
	js := fmt.Sprintf("window.__desktopShell && window.__desktopShell.start(%s, %s);", jsonString(secret), jsonValue(map[string]any{"capabilities": caps}))
	if !own {
		js += bar(name, update)
	}
	s.win.ExecJS(js)
	if own {
		s.first()
	}
}

func (s *shell) reply(id string, v any, err error) {
	ok := err == nil
	if err != nil {
		v = err.Error()
	}
	s.win.ExecJS(fmt.Sprintf("window.__desktopShell && window.__desktopShell.reply(%s, %v, %s)", jsonString(id), ok, jsonValue(v)))
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func jsonValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

var errCancelled = errors.New("cancelled")

func (s *shell) do(own bool, m message) (any, error) {
	switch m.Cap {
	case "openURL":
		var a struct{ URL string }
		json.Unmarshal(m.Args, &a)
		u, err := url.Parse(a.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto") {
			return nil, fmt.Errorf("%q is not a link your browser opens", a.URL)
		}
		return nil, s.app.Browser.OpenURL(a.URL)
	case "contextMenu":
		return s.contextMenu(m.Args)
	case "clipboard":
		var a struct {
			Text *string
		}
		json.Unmarshal(m.Args, &a)
		if a.Text != nil {
			s.app.Clipboard.SetText(*a.Text)
			return nil, nil
		}
		text, _ := s.app.Clipboard.Text()
		return text, nil
	case "pickFiles":
		return s.pickFiles(m.Args)
	case "saveFile":
		return nil, s.saveFile(m.Args)
	case "notify":
		var a struct{ Title, Body string }
		json.Unmarshal(m.Args, &a)
		return nil, notify(s.o.Name, a.Title, a.Body)
	case "picker":
		var a struct{ X, Y float64 }
		json.Unmarshal(m.Args, &a)
		s.picker(int(a.X), int(a.Y))
		return nil, nil
	case "restart":
		return nil, s.restart()
	}
	if f, ok := feature.Get(m.Cap); ok && !reserved[m.Cap] {
		return f(context.Background(), shellAPI{s}, m.Args)
	}
	if own {
		return s.doOwn(m)
	}
	return nil, fmt.Errorf("the shell has no capability %s", m.Cap)
}

// reserved are the names of the shell's own capabilities, which a feature
// of the app's can't take.
var reserved = map[string]bool{"hello": true, "shell": true, "picker": true, "restart": true, "state": true, "select": true,
	"retry": true, "local": true, "add": true, "remove": true, "settings": true, "back": true}

// appFeatures are the native features the app added, but for any that
// would take a name of the shell's.
func appFeatures() []string {
	var names []string
	for _, n := range feature.Names() {
		if !reserved[n] && !slices.Contains(capabilities, n) {
			names = append(names, n)
		}
	}
	return names
}

// shellAPI is what the shell offers the app's features.
type shellAPI struct{ s *shell }

func (a shellAPI) Get(path string) (*http.Response, error) {
	return a.s.request(http.MethodGet, path, nil)
}

func (a shellAPI) Confirm(title, message, button string) bool {
	answer := make(chan bool, 1)
	d := a.s.app.Dialog.Question().SetTitle(title).SetMessage(message).AttachToWindow(a.s.win)
	yes := d.AddButton(button).OnClick(func() { answer <- true })
	no := d.AddButton("Cancel").OnClick(func() { answer <- false })
	d.SetDefaultButton(yes).SetCancelButton(no)
	d.Show()
	return <-answer
}

// doOwn is what only the shell's own page may ask for.
func (s *shell) doOwn(m message) (any, error) {
	var a struct{ ID, Name, URL string }
	json.Unmarshal(m.Args, &a)
	switch m.Cap {
	case "state":
		return s.state(), nil
	case "select":
		sv, ok := s.servers.get(a.ID)
		if !ok {
			return nil, fmt.Errorf("there is no server %s", a.ID)
		}
		if err := s.servers.selectID(a.ID); err != nil {
			return nil, err
		}
		s.show(sv)
		return nil, nil
	case "retry":
		s.mu.Lock()
		sv := s.shown
		s.mu.Unlock()
		if sv.ID == "" {
			return nil, errors.New("no server is selected")
		}
		s.show(sv)
		return nil, nil
	case "local":
		if err := s.servers.addLocal(); err != nil {
			return nil, err
		}
		s.showLocal()
		return nil, nil
	case "add":
		address, err := normalize(a.URL)
		if err != nil {
			return nil, err
		}
		h, err := hello(context.Background(), address)
		if err != nil {
			return nil, err
		}
		if h.Project != "" && appstate.Project != "" && h.Project != appstate.Project {
			return nil, fmt.Errorf("%s is a server of %s, not %s", address, h.App, s.o.Name)
		}
		name := strings.TrimSpace(a.Name)
		if name == "" {
			u, _ := url.Parse(address)
			name = strings.Split(u.Hostname(), ".")[0]
		}
		if err := s.servers.add(Server{Name: name, URL: address}); err != nil {
			return nil, err
		}
		sv, _ := s.servers.selected()
		s.show(sv)
		return nil, nil
	case "remove":
		if err := s.servers.remove(a.ID); err != nil {
			return nil, err
		}
		s.mu.Lock()
		shown := s.shown.ID
		s.mu.Unlock()
		if shown == a.ID {
			s.mu.Lock()
			s.shown = Server{}
			s.mu.Unlock()
		}
		s.showPage(view{Page: "settings"})
		return nil, nil
	case "settings":
		s.openSettings()
		return nil, nil
	case "back":
		if sv, ok := s.servers.selected(); ok {
			s.show(sv)
			return nil, nil
		}
		s.showPage(view{Page: "welcome"})
		return nil, nil
	}
	return nil, fmt.Errorf("the shell has no capability %s", m.Cap)
}

// contextMenu opens a native menu where the page says, and answers with the
// index of the item chosen. A menu closed with nothing chosen never answers.
func (s *shell) contextMenu(raw json.RawMessage) (any, error) {
	var a struct {
		X, Y  float64
		Items []struct {
			Label   string
			Enabled bool
		}
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	chosen := make(chan int, 1)
	const name = "desktop:page-menu"
	menu := application.NewContextMenu(name)
	for i, it := range a.Items {
		if it.Label == "" {
			menu.AddSeparator()
			continue
		}
		menu.Add(it.Label).SetEnabled(it.Enabled).OnClick(func(*application.Context) { chosen <- i })
	}
	menu.Update()
	s.win.OpenContextMenu(&application.ContextMenuData{Id: name, X: int(a.X), Y: int(a.Y)})
	return <-chosen, nil
}

// picker opens the menu of servers, from the bar.
func (s *shell) picker(x, y int) {
	const name = "desktop:picker"
	menu := application.NewContextMenu(name)
	s.mu.Lock()
	shown := s.shown.ID
	s.mu.Unlock()
	for _, sv := range s.servers.list() {
		item := menu.AddCheckbox(sv.Name, sv.ID == shown)
		item.OnClick(func(*application.Context) {
			s.servers.selectID(sv.ID)
			s.show(sv)
		})
	}
	if len(s.servers.list()) > 0 {
		menu.AddSeparator()
	}
	menu.Add("Servers…").OnClick(func(*application.Context) { s.openSettings() })
	menu.Update()
	s.win.OpenContextMenu(&application.ContextMenuData{Id: name, X: x, Y: y})
}

// target is the server shown, its address and token, for a request the
// shell makes to it on the page's behalf.
func (s *shell) target() (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.shown.ID == Local && s.localURL != "":
		return s.localURL, s.localTok, nil
	case s.shown.URL != "":
		return s.shown.URL, "", nil
	}
	return "", "", errors.New("no server is shown")
}

func (s *shell) request(method, path string, body io.Reader) (*http.Response, error) {
	base, tok, err := s.target()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, base+path, body)
	if err != nil {
		return nil, err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("the server answered %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return resp, nil
}

// pickFiles opens the system's dialog, uploads each file chosen to the
// server, and answers with what the server calls them. A file never passes
// through the page.
func (s *shell) pickFiles(raw json.RawMessage) (any, error) {
	var a struct {
		Multiple bool
		Title    string
	}
	json.Unmarshal(raw, &a)
	d := s.app.Dialog.OpenFile().CanChooseFiles(true).AttachToWindow(s.win)
	if a.Title != "" {
		d.SetTitle(a.Title)
	}
	var paths []string
	var err error
	if a.Multiple {
		paths, err = d.PromptForMultipleSelection()
	} else {
		var p string
		p, err = d.PromptForSingleSelection()
		if p != "" {
			paths = []string{p}
		}
	}
	if err != nil {
		return nil, err
	}
	out := []server.File{}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		resp, err := s.request(http.MethodPost, "/desktop/files?name="+url.QueryEscape(filepath.Base(p)), f)
		f.Close()
		if err != nil {
			return nil, err
		}
		var up server.File
		err = json.NewDecoder(resp.Body).Decode(&up)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, up)
	}
	return out, nil
}

// saveFile asks where to save a file the server offers, and saves it there.
func (s *shell) saveFile(raw json.RawMessage) error {
	var a struct{ ID, Name string }
	json.Unmarshal(raw, &a)
	path, err := s.app.Dialog.SaveFile().SetFilename(a.Name).AttachToWindow(s.win).PromptForSingleSelection()
	if err != nil {
		return err
	}
	if path == "" {
		return errCancelled
	}
	resp, err := s.request(http.MethodGet, "/desktop/files/"+url.PathEscape(a.ID), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, resp.Body); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// notify shows a notification from the system.
func notify(app, title, body string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		script := fmt.Sprintf("display notification %s with title %s", appleString(body), appleString(title))
		cmd = exec.Command("osascript", "-e", script)
	case "linux":
		cmd = exec.Command("notify-send", "--app-name="+app, title, body)
	default:
		return errors.New("notifications are not supported here yet")
	}
	// What the command says is why it failed, such as no notification
	// service on a Linux desktop.
	if out, err := cmd.CombinedOutput(); err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s: %s", filepath.Base(cmd.Path), msg)
		}
		return fmt.Errorf("%s: %w", filepath.Base(cmd.Path), err)
	}
	return nil
}

func appleString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
