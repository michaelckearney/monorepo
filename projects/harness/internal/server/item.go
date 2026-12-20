package server

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// Item is a work item's issue and pull request, read from the platforms
// now, the files its branch changes, from the mirror, and its timeline: the
// issue's comments with what the audit log says happened.
func (s *Server) Item(ctx context.Context, n int) (api.Item, error) {
	s.mu.Lock()
	var it Item
	found := false
	for _, x := range s.items {
		if x.Issue == n {
			it, found = *x, true
			break
		}
	}
	s.mu.Unlock()
	if !found {
		return api.Item{}, fmt.Errorf("no item #%d", n)
	}
	is, err := s.issues.GetIssue(ctx, n)
	if err != nil {
		return api.Item{}, fmt.Errorf("the issue: %w", err)
	}
	out := api.Item{
		Issue: api.Issue{Number: is.Number, URL: is.URL, Title: is.Title, Body: is.Body, State: is.State,
			User: is.User, Time: rfc(is.Created), Labels: append([]string{}, is.Labels...)},
		Timeline: []api.Event{},
	}
	if it.Thread != nil {
		out.Issue.Thread = it.Thread.Link
	}
	for _, c := range is.Comments {
		out.Timeline = append(out.Timeline, api.Event{Time: rfc(c.Time), User: c.User, Body: c.Body})
	}
	// An item is one conversation, so the pull request's comments, such
	// as yours on a review, are in it too.
	if it.PR != 0 {
		if comments, err := s.git.PRComments(ctx, it.PR); err == nil {
			for _, c := range comments {
				out.Timeline = append(out.Timeline, api.Event{Time: rfc(c.Time), User: c.User, Body: c.Body, OnPR: true})
			}
		}
	}
	out.Timeline = append(out.Timeline, s.db.timeline(n)...)
	// Comments and events, by time, all in UTC so the text sorts; an event
	// at the same second as a comment stays after it.
	sort.SliceStable(out.Timeline, func(i, j int) bool { return out.Timeline[i].Time < out.Timeline[j].Time })
	if it.PR != 0 {
		pr, err := s.prView(ctx, it)
		if err != nil {
			return api.Item{}, fmt.Errorf("the pull request: %w", err)
		}
		out.PR = pr
	}
	return out, nil
}

func rfc(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (s *Server) prView(ctx context.Context, it Item) (*api.PR, error) {
	pr, err := s.git.GetPR(ctx, it.PR)
	if err != nil {
		return nil, err
	}
	v := &api.PR{Number: pr.Number, URL: pr.URL, Title: pr.Title, Body: pr.Body, State: pr.State, Draft: pr.Draft,
		User: pr.User, Time: rfc(pr.Created), Branch: it.Branch, Reviews: []api.Review{}, Files: []api.File{}}
	if pr.Merged {
		v.State = "merged"
	}
	if pr.Head != "" {
		if ci, err := s.ci.Status(ctx, pr.Head); err == nil {
			v.CI, v.CIText = ci.State, ci.Description
		}
	}
	if rs, err := s.git.Reviews(ctx, it.PR); err == nil {
		latest := map[string]int{}
		for _, r := range rs {
			state := map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes requested", "COMMENTED": "commented"}[r.State]
			if state == "" {
				continue
			}
			rv := api.Review{User: r.User, State: state, Time: rfc(r.Time)}
			if i, ok := latest[r.User]; ok {
				v.Reviews[i] = rv
			} else {
				latest[r.User] = len(v.Reviews)
				v.Reviews = append(v.Reviews, rv)
			}
		}
	}
	// The branch against main, from the mirror. A merged item's branch may
	// be gone; then there is no list.
	base := "main...refs/heads/" + it.Branch
	names, err := s.mirrorGit(ctx, "diff", "--name-status", base)
	if err != nil {
		return v, nil
	}
	counts, _ := s.mirrorGit(ctx, "diff", "--numstat", base)
	lines := map[string][2]int{}
	for _, l := range strings.Split(strings.TrimSpace(counts), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 3 {
			continue
		}
		a, errA := strconv.Atoi(f[0])
		d, errD := strconv.Atoi(f[1])
		if errA != nil || errD != nil {
			a, d = -1, -1
		}
		lines[f[len(f)-1]] = [2]int{a, d}
	}
	for _, l := range strings.Split(strings.TrimSpace(names), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 2 {
			continue
		}
		p := f[len(f)-1]
		c := lines[p]
		v.Files = append(v.Files, api.File{Status: f[0][:1], Path: p, Added: c[0], Deleted: c[1]})
	}
	return v, nil
}
