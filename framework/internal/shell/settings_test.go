package shell

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestAppearanceIsKeptByTheDesktopApp(t *testing.T) {
	dir := t.TempDir()
	p := loadAppearance(dir)
	if a := p.get(); a.Theme != "" || a.Mode != "system" || len(a.Themes) != 0 {
		t.Fatalf("a new appearance: %+v, want the default theme, following the system", a)
	}
	if _, err := p.setMode("sepia"); err == nil {
		t.Fatal("a mode that is not light, dark, or system was kept")
	}
	if _, err := p.setMode("dark"); err != nil {
		t.Fatal(err)
	}
	mine := SavedTheme{Name: "Mine", Light: map[string]string{"primary": "red"}, Dark: map[string]string{"primary": "pink"}}
	if _, err := p.save("", mine); err != nil {
		t.Fatal(err)
	}
	if _, err := p.save("", SavedTheme{Name: " ", Light: mine.Light, Dark: mine.Dark}); err == nil {
		t.Fatal("a theme with no name was saved")
	}
	if _, err := p.save("", SavedTheme{Name: "Mine", Light: mine.Light, Dark: mine.Dark}); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("a second theme named Mine: %v", err)
	}
	// Renaming keeps its place, and it stays in use.
	ours := mine
	ours.Name = "Ours"
	a, err := p.save("Mine", ours)
	if err != nil {
		t.Fatal(err)
	}
	if a.Theme != "Ours" || len(a.Themes) != 1 || a.Themes[0].Name != "Ours" {
		t.Fatalf("after renaming: %+v", a)
	}
	// Renaming onto another of yours fails and changes nothing; saving
	// without renaming keeps its place.
	p.save("", SavedTheme{Name: "Other", Light: mine.Light, Dark: mine.Dark})
	if a, err = p.save("Other", ours); err == nil || a.Theme != "Other" || len(a.Themes) != 2 {
		t.Fatalf("renamed onto another: %+v, %v", a, err)
	}
	if a, _ = p.save("Ours", ours); a.Themes[0].Name != "Ours" || len(a.Themes) != 2 {
		t.Fatalf("saved again: %+v", a)
	}
	p.remove("Other")

	// Kept in the desktop app's data folder, for every server it shows.
	a = loadAppearance(dir).get()
	if a.Theme != "Ours" || a.Mode != "dark" || a.Themes[0].Dark["primary"] != "pink" {
		t.Fatalf("read again: %+v", a)
	}

	// Deleting the theme in use goes back to the default.
	if a, _ = p.remove("Ours"); a.Theme != "" || len(a.Themes) != 0 {
		t.Fatalf("after deleting: %+v", a)
	}
}

func TestAppearanceAdoptsAnAppsThemesOnce(t *testing.T) {
	old := Appearance{Theme: "Mine", Mode: "light", Themes: []SavedTheme{
		{Name: "Mine", Light: map[string]string{"primary": "red"}, Dark: map[string]string{"primary": "pink"}},
		{Name: "Broken"},
	}}
	p := loadAppearance(t.TempDir())
	a, err := p.adopt(old)
	if err != nil {
		t.Fatal(err)
	}
	if a.Theme != "Mine" || a.Mode != "light" || len(a.Themes) != 1 {
		t.Fatalf("adopted: %+v, want Mine in use, light, and only the theme with colours", a)
	}
	// Once the desktop app keeps an appearance, it is not replaced.
	p.use("Nord")
	if a, _ = p.adopt(Appearance{Theme: "Other", Themes: []SavedTheme{{Name: "Other", Light: old.Themes[0].Light, Dark: old.Themes[0].Dark}}}); a.Theme != "Nord" || len(a.Themes) != 1 {
		t.Fatalf("adopted again: %+v", a)
	}

	// Nor is one you chose before an app ever offered its own.
	q := loadAppearance(t.TempDir())
	q.setMode("dark")
	if a, _ = q.adopt(old); a.Mode != "dark" || len(a.Themes) != 0 {
		t.Fatalf("adopted over your own: %+v", a)
	}
}

func TestWindowTitleNamesTheServer(t *testing.T) {
	if got := windowTitle("Harbor", thisComputer); got != "Harbor" {
		t.Errorf("on this computer: %q, want Harbor", got)
	}
	if got := windowTitle("Harbor", Server{ID: "a1", Name: "Home server", URL: "https://home.example"}); got != "Harbor — Home server" {
		t.Errorf("on a server: %q, want Harbor — Home server", got)
	}
}

func TestThisComputersServerKeepsItsPort(t *testing.T) {
	dir := t.TempDir()
	ln, err := listenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	again, err := listenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Addr().(*net.TCPAddr).Port; got != port {
		t.Fatalf("the second launch is on port %d, want %d", got, port)
	}
	// Taken by another program: a new port, kept for next time.
	other, err := listenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	defer other.Close()
	moved := other.Addr().(*net.TCPAddr).Port
	if moved == port {
		t.Fatal("listened twice on one port")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, portFile)); strings.TrimSpace(string(b)) != fmt.Sprint(moved) {
		t.Fatalf("kept %q, want %d", b, moved)
	}
	// Another mode has another data folder, and so a port of its own.
	dev, err := listenLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	if dev.Addr().(*net.TCPAddr).Port == moved {
		t.Fatal("two data folders share a port")
	}
}

func TestMenuHasSettingsAndRestartsToUpdateQuietly(t *testing.T) {
	if runtime.GOOS == "darwin" {
		// Wails reads the app name when creating the native About and Quit roles.
		// Initialize it as the shell does before assembling the menu.
		application.New(application.Options{Name: "Harbor"})
	}
	var did []string
	m, restart := menu("Harbor", []Submenu{{Title: "Notes", Items: []MenuItem{{Label: "New note", Event: "new-note"}}}}, menuActions{
		event:    func(e string) { did = append(did, e) },
		settings: func() { did = append(did, "settings") },
		servers:  func() { did = append(did, "servers") },
		restart:  func() { did = append(did, "restart") },
	})
	settings := m.FindByLabel("Settings…")
	if settings == nil || settings.GetAccelerator() == "" {
		t.Fatalf("no Settings… on a shortcut: %v", settings)
	}
	if m.FindByLabel("Servers…") == nil {
		t.Fatal("no Servers…")
	}
	// Restart to Update is there, hidden until an update is ready: no
	// dialog says so, and no bar.
	if restart == nil || restart.Label() != "Restart to Update" || !restart.Hidden() {
		t.Fatalf("Restart to Update: %v", restart)
	}
	if m.FindByLabel("Restart to Update") != restart {
		t.Fatal("Restart to Update is not in the menu")
	}
}

func TestPagesGetNoBar(t *testing.T) {
	js := helloScript("s3cret", []string{"openURL", "servers"})
	if !strings.Contains(js, `start("s3cret", {"capabilities":["openURL","servers"]})`) {
		t.Fatalf("the page is not given its secret and capabilities: %s", js)
	}
	// The script gives the page its secret and draws nothing: no bar over
	// a server's page, and nothing moves the page down.
	for _, drawn := range []string{"createElement", "attachShadow", "padding-top", "desktop-shell-bar"} {
		if strings.Contains(js, drawn) {
			t.Errorf("the hello script draws on the page (%s): %s", drawn, js)
		}
	}
}

func TestAServersPageAsksBeforeChangingTheServers(t *testing.T) {
	var asked []string
	answer := false
	s := &shell{o: Options{Name: "Harbor"}, servers: loadServers(t.TempDir()), shown: thisComputer}
	s.ask = func(title, _, _ string) bool {
		asked = append(asked, title)
		return answer
	}
	if err := s.servers.add(Server{Name: "Home server", URL: "https://home.example"}); err != nil {
		t.Fatal(err)
	}
	s.servers.selectID(Local)
	home := s.servers.list()[1]

	got, err := s.serversOp([]byte(`{"op":"list"}`), true)
	if err != nil {
		t.Fatal(err)
	}
	list := got.(serverList)
	if len(list.Servers) != 2 || list.Servers[0].ID != Local || list.Servers[1].Name != "Home server" || list.Shown != Local {
		t.Fatalf("the list: %+v", list)
	}
	if len(asked) != 0 {
		t.Fatalf("asked to list: %v", asked)
	}

	// Declined, nothing changes.
	for _, op := range []string{`{"op":"select","id":"` + home.ID + `"}`, `{"op":"remove","id":"` + home.ID + `"}`} {
		if _, err := s.serversOp([]byte(op), true); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"Switch to Home server?", "Remove Home server?"}; fmt.Sprint(asked) != fmt.Sprint(want) {
		t.Fatalf("asked %q, want %q", asked, want)
	}
	if len(s.servers.list()) != 2 || s.servers.selected().ID != Local {
		t.Fatalf("a declined change changed the servers: %+v", s.servers.list())
	}

	// Agreed, it is removed.
	answer = true
	got, err = s.serversOp([]byte(`{"op":"remove","id":"`+home.ID+`"}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if list := got.(serverList); len(list.Servers) != 1 {
		t.Fatalf("after removing: %+v", list)
	}
	// This computer is always there.
	if _, err := s.serversOp([]byte(`{"op":"remove","id":"local"}`), true); err == nil {
		t.Fatal("this computer was removed")
	}
}
