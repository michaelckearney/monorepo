package server

import (
	"net/http/httptest"
	"testing"
)

func TestSessionFor(t *testing.T) {
	sess := &Session{}
	s := &Server{sessions: map[string]*Session{"tok": sess}}
	for _, c := range []struct {
		header, value string
		want          *Session
	}{
		{"Authorization", "Bearer tok", sess},
		{"X-Api-Key", "tok", sess}, // Claude Code's ANTHROPIC_API_KEY
		{"X-Api-Key", "other", nil},
		{"Authorization", "tok", nil},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set(c.header, c.value)
		if got := s.sessionFor(r); got != c.want {
			t.Errorf("%s: %s gives %v, want %v", c.header, c.value, got, c.want)
		}
	}
}
