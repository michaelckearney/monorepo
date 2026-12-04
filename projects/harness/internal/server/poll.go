package server

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// pollOverlap is how far each poll reaches back past the last one, for an
// event a platform lists a little late. Events carry IDs, so one seen twice
// is skipped.
const pollOverlap = 10 * time.Second

// poll asks the platforms the harness polls what happened, every
// harness.yaml poll: GitHub, and Discord. Then it reads, for itself, CI on
// the open items' heads and whether someone else changed main.
func (s *Server) poll(ctx context.Context) {
	since, err := time.Parse(time.RFC3339Nano, s.db.get("polled"))
	if err != nil {
		// The first start: what came before it is not the harness's.
		since = time.Now()
	}
	seen := map[string]time.Time{}
	tick := time.NewTicker(s.host.Poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		start := time.Now()
		sources := []platform.Poller{s.git}
		if p, ok := s.msg.(platform.Poller); ok {
			sources = append(sources, p)
		}
		ok := true
		for _, p := range sources {
			events, err := p.Poll(ctx, since.Add(-pollOverlap))
			if err != nil {
				log.Printf("poll: %v", err)
				ok = false
				continue
			}
			for _, e := range events {
				if _, dup := seen[e.ID]; dup && e.ID != "" {
					continue
				}
				seen[e.ID] = start
				s.handle(e)
			}
		}
		s.pollCI(ctx)
		s.pollMain(ctx)
		if ok {
			since = start
			s.db.set("polled", start.Format(time.RFC3339Nano))
		}
		for id, t := range seen {
			if time.Since(t) > 10*time.Minute {
				delete(seen, id)
			}
		}
	}
}

// pollCI reads CI on the head of each open item whose CI has not finished.
func (s *Server) pollCI(ctx context.Context) {
	if err := s.fetch(ctx); err != nil {
		log.Printf("poll: %v", err)
		return
	}
	s.mu.Lock()
	waiting := slices.DeleteFunc(slices.Clone(s.items), func(it *Item) bool {
		return it.State != "open" || (it.CI != "" && it.CI != "pending")
	})
	s.mu.Unlock()
	for _, it := range waiting {
		head := s.rev(ctx, "refs/heads/"+it.Branch)
		if head == "" {
			continue
		}
		ci, err := s.git.Status(ctx, head)
		if err != nil || ci.State == "pending" {
			continue
		}
		s.handle(platform.Event{Kind: platform.CICompleted, SHA: head, State: ci.State, Text: ci.Description})
	}
}

// pollMain notices a change to main that the harness did not make, such as
// your push. The merge gate holds gateMu while it merges, and records the
// new main before letting go, so its own merges are not mistaken for yours.
func (s *Server) pollMain(ctx context.Context) {
	s.gateMu.Lock()
	defer s.gateMu.Unlock()
	head := s.rev(ctx, "refs/heads/main")
	known := s.db.get("main")
	if head == "" || head == known {
		return
	}
	s.db.set("main", head)
	if known == "" {
		return
	}
	who, _ := s.mirrorGit(ctx, "log", "-1", "--format=%an", head)
	s.handle(platform.Event{Kind: platform.MainPushed, SHA: head, User: strings.TrimSpace(who)})
}
