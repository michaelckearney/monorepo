package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
	"net/url"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
)

// serverList is what Settings' Connections shows: the servers, and the one
// shown.
type serverList struct {
	Servers []Server `json:"servers"`
	Shown   string   `json:"shown"`
}

func (s *shell) serverList() serverList {
	s.mu.Lock()
	shown := s.shown.ID
	s.mu.Unlock()
	list := s.servers.list()
	for i := range list {
		list[i].SSH = nil
	}
	return serverList{Servers: list, Shown: shown}
}

// serversOp is the servers capability: what Settings' Connections, in a
// server's page, asks for. ask is whether to ask you first: a server's
// page may be a remote server's, which must not add, remove, or switch
// your servers unasked. What you decline changes nothing.
func (s *shell) serversOp(raw json.RawMessage, ask bool) (any, error) {
	var a struct{ Op, ID, Name, URL string }
	json.Unmarshal(raw, &a)
	switch a.Op {
	case "edit":
		sv, ok := s.servers.get(a.ID)
		if !ok || sv.ID == Local {
			return nil, fmt.Errorf("Select a saved server")
		}
		s.showPage(view{Page: "settings", Server: &sv})
		return s.serverList(), nil
	case "manage":
		s.openServers()
		return s.serverList(), nil
	case "list":
		return s.serverList(), nil
	case "select":
		sv, ok := s.servers.get(a.ID)
		if !ok {
			return nil, fmt.Errorf("there is no server %s", a.ID)
		}
		if ask && !s.confirm("Switch to "+sv.Name+"?", fmt.Sprintf("%s will show %s.", s.o.Name, sv.Name), "Switch") {
			return s.serverList(), nil
		}
		return s.serverList(), s.selectServer(a.ID)
	case "add":
		ok, err := s.addServer(a.Name, a.URL, ask)
		if err != nil || !ok {
			return s.serverList(), err
		}
		return s.serverList(), nil
	case "remove":
		_, err := s.removeServer(a.ID, ask)
		return s.serverList(), err
	}
	return nil, fmt.Errorf("the servers capability has no %q", a.Op)
}

func (s *shell) confirm(title, message, button string) bool {
	if s.ask != nil {
		return s.ask(title, message, button)
	}
	return shellAPI{s}.Confirm(title, message, button)
}

// Credentials stay in the shell. Test a separate connection before replacing
// the saved entry, leaving the current tunnel active until the user returns.
func (s *shell) editServer(next Server) error {
	old, ok := s.servers.get(next.ID)
	if !ok || old.ID == Local || (old.SSH == nil) != (next.SSH == nil) {
		return fmt.Errorf("Select a saved server")
	}
	next.Name = strings.TrimSpace(next.Name)
	if next.Name == "" {
		return fmt.Errorf("Enter a name")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	address := next.URL
	if next.SSH != nil {
		next.Port = old.Port
		next.URL = next.SSH.User + "@" + next.SSH.Host
		url, _, close, err := next.SSH.Tunnel(ctx, managed.Host{Project: appstate.Project, Port: next.Port})
		if err != nil {
			return err
		}
		defer close()
		address = url
	} else {
		normalized, err := normalize(address)
		if err != nil {
			return err
		}
		next.URL = normalized
		address = normalized
	}
	h, err := hello(ctx, address)
	if err != nil {
		return err
	}
	if h.Project != "" && appstate.Project != "" && h.Project != appstate.Project {
		return fmt.Errorf("Expected %s, reached %s", s.o.Name, h.App)
	}
	return s.servers.replace(next)
}

// selectServer selects a server and shows it.
func (s *shell) selectServer(id string) error {
	sv, ok := s.servers.get(id)
	if !ok {
		return fmt.Errorf("there is no server %s", id)
	}
	if err := s.servers.selectID(id); err != nil {
		return err
	}
	s.show(sv)
	return nil
}

// addServer adds the server at an address you typed, if it is a server of
// this app, and shows it. With ask, it asks you first, and says whether you
// agreed.
func (s *shell) addServer(name, address string, ask bool) (bool, error) {
	address, err := normalize(address)
	if err != nil {
		return false, err
	}
	h, err := hello(context.Background(), address)
	if err != nil {
		return false, err
	}
	if h.Project != "" && appstate.Project != "" && h.Project != appstate.Project {
		return false, fmt.Errorf("%s is a server of %s, not %s", address, h.App, s.o.Name)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		u, _ := url.Parse(address)
		name = strings.Split(u.Hostname(), ".")[0]
	}
	if ask && !s.confirm("Add "+name+"?", fmt.Sprintf("%s will add the server at %s and switch to it.", s.o.Name, address), "Add") {
		return false, nil
	}
	if err := s.servers.add(Server{Name: name, URL: address}); err != nil {
		return false, err
	}
	s.show(s.servers.selected())
	return true, nil
}

// removeServer removes a server. If it was shown, this computer is shown
// instead. With ask, it asks you first, and says whether you agreed.
func (s *shell) removeServer(id string, ask bool) (bool, error) {
	sv, ok := s.servers.get(id)
	if !ok {
		return false, fmt.Errorf("there is no server %s", id)
	}
	if id == Local {
		return false, s.servers.remove(id)
	}
	if ask && !s.confirm("Remove "+sv.Name+"?", fmt.Sprintf("%s will forget the server at %s.", s.o.Name, sv.URL), "Remove") {
		return false, nil
	}
	if err := s.servers.remove(id); err != nil {
		return false, err
	}
	s.mu.Lock()
	shown := s.shown.ID == id
	s.mu.Unlock()
	if shown {
		s.show(thisComputer)
	}
	return true, nil
}

// appearanceOp is the appearance capability: the theme and mode the app
// wears, which the desktop app keeps for every server. Each change answers
// with the appearance as it is now.
func (s *shell) appearanceOp(raw json.RawMessage) (any, error) {
	var a struct {
		Op, Mode, Name, Original string
		Theme                    SavedTheme
		From                     Appearance
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	switch a.Op {
	case "get":
		return s.appearance.get(), nil
	case "mode":
		return s.appearance.setMode(a.Mode)
	case "use":
		return s.appearance.use(a.Name)
	case "save":
		return s.appearance.save(a.Original, a.Theme)
	case "remove":
		return s.appearance.remove(a.Name)
	case "adopt":
		return s.appearance.adopt(a.From)
	}
	return nil, fmt.Errorf("the appearance capability has no %q", a.Op)
}
