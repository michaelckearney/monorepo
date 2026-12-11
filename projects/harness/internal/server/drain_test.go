package server

import (
	"context"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
)

// TestDrainStartsNoSession: once the harness drains for a newer runtime,
// a queued task that could start stays queued, and says why.
func TestDrainStartsNoSession(t *testing.T) {
	t.Parallel()
	task := &Task{ID: "t1", Bot: "chat", Band: "queued"}
	s := &Server{
		repo:  &config.Repo{Bots: map[string]config.Bot{"chat": {Agents: []string{"mock"}}}},
		ready: map[string]bool{"docker": true, "mock": true},
		tasks: []*Task{task},
		wake:  make(chan struct{}, 1),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.schedule(ctx)
	s.Drain()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		band, why := task.Band, task.Why
		s.mu.Unlock()
		if band != "queued" {
			t.Fatalf("the task started while draining: %s", band)
		}
		if why == "waiting for the harness to update" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the task waits for %q", why)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
