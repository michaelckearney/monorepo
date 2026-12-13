package server

import (
	"context"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
)

// A reading whose window has reset is dropped, and the queue looks again,
// so a task waiting for usage starts with no session to bring a reply.
func TestUsageReadingExpiresAtItsReset(t *testing.T) {
	s := &Server{
		repo:   &config.Repo{},
		wake:   make(chan struct{}, 1),
		usage:  map[string]int{"claude-code": 19, "opencode": 50},
		resets: map[string]time.Time{"claude-code": time.Now().Add(time.Hour), "opencode": {}},
	}
	s.readUsage(context.Background())
	if s.usage["claude-code"] != 19 || len(s.wake) != 0 {
		t.Fatalf("a reading before its reset was dropped: %v", s.usage)
	}

	s.resets["claude-code"] = time.Now().Add(-time.Second)
	s.readUsage(context.Background())
	if _, ok := s.usage["claude-code"]; ok {
		t.Errorf("the reading outlived its reset: %v", s.usage)
	}
	if s.usage["opencode"] != 50 {
		t.Errorf("a reading with no reset time was dropped: %v", s.usage)
	}
	if len(s.wake) != 1 {
		t.Error("the queue wasn't told to look again")
	}
}
