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

// menu is the application menu: the standard menus, with the app's own
// added. A File or Help menu in project.yaml fills that standard place;
// any other goes between View and Window, where macOS apps put theirs.
//
// Wails has a default menu of its own, but its Help menu opens wails.io in
// the app's window.
//
// Choosing an item of the app's calls event with its event name, which the
// shell sends to the server's page, where onMenu in @desktop hears it.
// Servers… opens the shell's settings, where the servers are.
func menu(name, settings string, menus []Submenu, event func(string), servers func()) *application.Menu {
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

	m := application.NewMenu()
	if mac {
		app := m.AddSubmenu(name)
		app.AddRole(application.About)
		app.AddSeparator()
		if settings != "" {
			addItem(app, MenuItem{Label: "Settings…", Key: "CmdOrCtrl+,", Event: settings}, event)
		}
		app.Add("Servers…").OnClick(func(*application.Context) { servers() })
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
		if settings != "" {
			addItem(f, MenuItem{Label: "Settings…", Key: "CmdOrCtrl+,", Event: settings}, event)
		}
		f.Add("Servers…").OnClick(func(*application.Context) { servers() })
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
	return m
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
