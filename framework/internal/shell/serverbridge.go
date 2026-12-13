package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
)

// ServerList is the servers the desktop app knows, This computer first, and
// the one in the window, as the bridge's servers call answers.
type ServerList struct {
	Servers []Server `json:"servers"`
	Shown   string   `json:"shown"`
}

func (s *shell) serverList() ServerList {
	s.mu.Lock()
	shown := s.shown.ID
	s.mu.Unlock()
	if shown == "" {
		shown = s.servers.selected().ID
	}
	return ServerList{Servers: s.servers.list(), Shown: shown}
}

// serverCall is a bridge call for the servers, from the shared Servers part
// of Settings: in the shell's own page, or in a server's. A server's page
// may be a remote server's, so before it adds a server or shows another in
// the window, the shell asks you. addServer and switchServer answer whether
// they did it.
func (s *shell) serverCall(own bool, cap string, raw json.RawMessage) (any, error) {
	var a struct{ ID, Name, URL string }
	json.Unmarshal(raw, &a)
	switch cap {
	case "servers":
		return s.serverList(), nil
	case "addServer":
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
		if !own && !s.confirm("Add a server?", fmt.Sprintf("%s asks to add %s, at %s, to your servers.", s.asking(), name, address), "Add", "Don't add") {
			return false, nil
		}
		if _, err := s.servers.add(Server{Name: name, URL: address}); err != nil {
			return nil, err
		}
		s.changed(own)
		return true, nil
	case "removeServer":
		if _, ok := s.servers.get(a.ID); !ok {
			return nil, fmt.Errorf("there is no server %s", a.ID)
		}
		if err := s.servers.remove(a.ID); err != nil {
			return nil, err
		}
		s.mu.Lock()
		wasShown := s.shown.ID == a.ID
		s.mu.Unlock()
		// The window can't go on showing a server you removed: it shows
		// This computer, as the list now selects.
		if wasShown && !own {
			s.display(s.servers.selected())
			return nil, nil
		}
		if wasShown {
			s.mu.Lock()
			s.shown = thisComputer
			s.mu.Unlock()
		}
		s.changed(own)
		return nil, nil
	case "switchServer":
		sv, ok := s.servers.get(a.ID)
		if !ok {
			return nil, fmt.Errorf("there is no server %s", a.ID)
		}
		s.mu.Lock()
		same := s.shown.ID == sv.ID
		s.mu.Unlock()
		if same && !own {
			return true, nil
		}
		if !own && !s.confirm("Switch servers?", fmt.Sprintf("%s asks to show %s in this window instead.", s.asking(), describe(sv)), "Switch", "Stay") {
			return false, nil
		}
		if err := s.servers.selectID(sv.ID); err != nil {
			return nil, err
		}
		s.display(sv)
		return true, nil
	}
	return nil, fmt.Errorf("the shell has no capability %s", cap)
}

// asking names the server whose page asks, for a question to you.
func (s *shell) asking() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown.ID == Local || s.shown.Name == "" {
		return "This computer's page"
	}
	return fmt.Sprintf("The page of %s (%s)", s.shown.Name, s.shown.URL)
}

// describe is a server as a question names it.
func describe(sv Server) string {
	if sv.URL == "" {
		return sv.Name
	}
	return fmt.Sprintf("%s, at %s,", sv.Name, sv.URL)
}

// changed tells the shell's own page that the list changed, so it shows it
// again. A server's page asks for the list again itself.
func (s *shell) changed(own bool) {
	if own && s.refresh != nil {
		s.refresh()
	}
}

// windowTitle is the window's title while it shows sv: the app's, and the
// server's name when it isn't This computer, as "Harbor — Home server".
func windowTitle(app string, sv Server) string {
	if sv.ID == Local || sv.Name == "" {
		return app
	}
	return app + " — " + sv.Name
}
