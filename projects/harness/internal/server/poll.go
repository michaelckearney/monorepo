package server

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// pollOverlap is how far each poll reaches back past the last one, for an
// event a platform lists a little late. Events carry IDs, so one seen twice
// is skipped.
const pollOverlap = 10 * time.Second

// poll asks the configured providers what happened, every harness.yaml poll. Then it reads,
// for itself, CI on the open items' heads and whether someone else changed
// main, and brings the messaging platform's cards and digest up to date.
func (s *Server) poll(ctx context.Context) {
	type feed struct {
		poll    func(context.Context, time.Time) ([]platform.Event, error)
		include func(platform.Event) bool
		key     string
		since   time.Time
		seen    map[string]time.Time
	}
	issueEvent := func(e platform.Event) bool {
		switch e.Kind {
		case platform.IssueClosed, platform.IssueCommented, platform.IssueReopened, platform.IssueLabeled:
			return true
		}
		return false
	}
	feeds := []feed{{poll: s.git.Poll, key: "polled"}}
	if !s.sharedIssues {
		feeds[0].include = func(e platform.Event) bool { return !issueEvent(e) }
		feeds = append(feeds, feed{poll: s.issues.Poll, key: "issues.polled", include: issueEvent})
	}
	for i := range feeds {
		f := &feeds[i]
		f.seen = make(map[string]time.Time)
		var err error
		f.since, err = time.Parse(time.RFC3339Nano, s.db.get(f.key))
		if err != nil {
			f.since = time.Now()
		}
	}
	tick := time.NewTicker(s.host.Poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		start := time.Now()
		for i := range feeds {
			f := &feeds[i]
			events, err := f.poll(ctx, f.since.Add(-pollOverlap))
			if err != nil {
				log.Printf("poll %s: %v", f.key, err)
				continue
			}
			for _, e := range events {
				if f.include != nil && !f.include(e) {
					continue
				}
				if _, dup := f.seen[e.ID]; dup && e.ID != "" {
					continue
				}
				f.seen[e.ID] = start
				s.handle(e)
			}
			f.since = start
			s.db.set(f.key, start.Format(time.RFC3339Nano))
			for id, at := range f.seen {
				if start.Sub(at) > 10*time.Minute {
					delete(f.seen, id)
				}
			}
		}
		s.pollCI(ctx)
		s.pollMain(ctx)
		s.cards(ctx)
		s.watchMain(ctx)
		s.digest(ctx)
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
		return it.State != "open" || (it.CI != "" && it.CI != "pending" && it.EvidenceFor == "")
	})
	s.mu.Unlock()
	for _, it := range waiting {
		head := s.rev(ctx, "refs/heads/"+it.Branch)
		if head == "" {
			continue
		}
		s.mu.Lock()
		current := it.CI == "success" && it.EvidenceFor == head
		s.mu.Unlock()
		if current {
			continue
		}
		ci, err := s.ci.Status(ctx, head)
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
	if s.host.CI.Platform == config.Builtin {
		if _, err := s.ci.Status(ctx, head); err != nil {
			log.Printf("starting CI on main: %v", err)
			return
		}
	}
	s.db.set("main", head)
	if known == "" {
		return
	}
	who, _ := s.mirrorGit(ctx, "log", "-1", "--format=%an", head)
	s.handle(platform.Event{Kind: platform.MainPushed, SHA: head, User: strings.TrimSpace(who)})
}
