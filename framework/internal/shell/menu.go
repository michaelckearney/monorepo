package shell

import (
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Submenu is one of the app's own menus from project.yaml.
type Submenu struct {
	Title string
	Items []MenuItem
}

// MenuItem is one item. An empty Label is a separator.
type MenuItem struct {
	Label string
	Key   string
	Event string
}

// menuActions are what the menu's own items do.
type menuActions struct {
	// event sends an item of the app's to the server's page.
	event func(string)
	// settings opens Settings, servers the shell's list of servers, and
	// restart restarts into an update that is ready.
	settings, servers, restart func()
}

// menu is the application menu: the standard menus, with the app's own
// added. A File or Help menu in project.yaml fills that standard place;
// any other goes between View and Window, where macOS apps put theirs.
//
// Wails has a default menu of its own, but its Help menu opens wails.io in
// the app's window.
//
// Choosing an item of the app's calls a.event with its event name, which the
// shell sends to the server's page, where onMenu in @desktop hears it.
// Settings… is every app's, on ⌘,. Servers… opens the shell's list of
// servers. Restart to Update is hidden until an update is ready: menu
// returns it, to show then, quietly, with no dialog.
func menu(name string, menus []Submenu, a menuActions) (*application.Menu, *application.MenuItem) {
	event := a.event
	mac := runtime.GOOS == "darwin"
	var file, help []MenuItem
	var others []Submenu
	for _, s := range menus {
		switch s.Title {
		case "File":
			file = s.Items
		case "Help":
			help = s.Items
		default:
			others = append(others, s)
		}
	}
	// The app's own items: Settings…, Servers…, and Restart to Update.
	var restart *application.MenuItem
	own := func(m *application.Menu) {
		m.Add("Settings…").SetAccelerator("CmdOrCtrl+,").OnClick(func(*application.Context) { a.settings() })
		if a.servers != nil {
			m.Add("Servers…").OnClick(func(*application.Context) { a.servers() })
		}
		restart = m.Add("Restart to Update").SetHidden(true)
		restart.OnClick(func(*application.Context) { a.restart() })
	}

	m := application.NewMenu()
	if mac {
		app := m.AddSubmenu(name)
		app.AddRole(application.About)
		app.AddSeparator()
		own(app)
		app.AddSeparator()
		app.AddRole(application.ServicesMenu)
		app.AddSeparator()
		app.AddRole(application.Hide)
		app.AddRole(application.HideOthers)
		app.AddRole(application.UnHide)
		app.AddSeparator()
		app.AddRole(application.Quit)
	}

	f := m.AddSubmenu("File")
	addItems(f, file, event)
	if len(file) > 0 {
		f.AddSeparator()
	}
	if mac {
		f.AddRole(application.CloseWindow)
	} else {
		own(f)
		f.AddSeparator()
		f.AddRole(application.Quit)
	}

	// Without an Edit menu, macOS has nothing to route ⌘C and ⌘V through, and
	// copy and paste do nothing in the window.
	m.AddRole(application.EditMenu)
	m.AddRole(application.ViewMenu)
	for _, s := range others {
		addItems(m.AddSubmenu(s.Title), s.Items, event)
	}
	m.AddRole(application.WindowMenu)
	if len(help) > 0 {
		addItems(m.AddSubmenu("Help"), help, event)
	}
	return m, restart
}

func addItems(m *application.Menu, items []MenuItem, event func(string)) {
	for _, it := range items {
		addItem(m, it, event)
	}
}

func addItem(m *application.Menu, it MenuItem, event func(string)) {
	if it.Label == "" {
		m.AddSeparator()
		return
	}
	item := m.Add(it.Label)
	if it.Key != "" {
		item.SetAccelerator(it.Key)
	}
	name := it.Event
	item.OnClick(func(*application.Context) { event(name) })
}
