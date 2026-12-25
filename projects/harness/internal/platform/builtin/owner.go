package builtin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// What you do on the Issues and Repository pages. Each is recorded as an
// event, which the control plane hears at its next poll, as it hears what
// you do on GitHub.

// Summary is an issue or PR in a list.
type Summary struct {
	Number   int      `json:"number"`
	PR       bool     `json:"pr"`
	Title    string   `json:"title"`
	User     string   `json:"user"`
	State    string   `json:"state"` // open, closed, merged
	Draft    bool     `json:"draft"`
	Labels   []string `json:"labels"`
	Created  string   `json:"created"`
	Updated  string   `json:"updated"`
	Comments int      `json:"comments"`
	Head     string   `json:"head"`
}

func (p *Platform) summary(ctx context.Context, r row) Summary {
	s := Summary{Number: r.Number, PR: r.PR, Title: r.Title, User: r.User, State: r.State, Draft: r.Draft,
		Labels: r.Labels, Created: r.Created, Updated: r.Updated, Head: r.Head}
	if r.Merged {
		s.State = "merged"
	}
	p.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM comments WHERE number = ?", r.Number).Scan(&s.Comments)
	return s
}

// List is the issues or PRs a search finds, newest first, in GitHub's
// words: is:issue is:open, and the like.
func (p *Platform) List(ctx context.Context, q string) ([]Summary, error) {
	rows, err := p.list(ctx, q)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, r := range rows {
		out = append(out, p.summary(ctx, r))
	}
	return out, nil
}

// Post is a comment or a review, in a conversation.
type Post struct {
	User  string `json:"user"`
	Body  string `json:"body"`
	Time  string `json:"time"`
	Verb  string `json:"verb"`  // commented, approved, requested changes, opened
	State string `json:"state"` // a review's: APPROVED, CHANGES_REQUESTED, COMMENTED
}

// Detail is an issue or PR, with its conversation: its comments and, for
// a PR, its reviews, in order.
type Detail struct {
	Summary
	Body  string            `json:"body"`
	Posts []Post            `json:"posts"`
	Base  string            `json:"base"`
	SHA   string            `json:"sha"`
	Files []platform.PRFile `json:"files"`
	CI    *Run              `json:"ci"`
	// MergeSHA is the commit a merged PR made.
	MergeSHA string `json:"mergeSha"`
}

// Detail is issue or PR n, as its page shows it.
func (p *Platform) Detail(ctx context.Context, n int) (Detail, error) {
	r, err := p.get(ctx, n)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Summary: p.summary(ctx, r), Body: r.Body, Posts: []Post{}}
	cs, err := p.comments(ctx, n)
	if err != nil {
		return d, err
	}
	for _, c := range cs {
		d.Posts = append(d.Posts, Post{User: c.User, Body: c.Body, Time: c.Time.UTC().Format("2006-01-02T15:04:05Z"), Verb: "commented"})
	}
	if r.PR {
		pr := p.pr(ctx, r)
		d.Base, d.SHA, d.MergeSHA = r.Base, pr.Head, r.MergeSHA
		rs, _ := p.Reviews(ctx, n)
		for _, rv := range rs {
			verb := map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "requested changes", "COMMENTED": "reviewed"}[rv.State]
			d.Posts = append(d.Posts, Post{User: rv.User, Body: rv.Body, Time: rv.Time.UTC().Format("2006-01-02T15:04:05Z"), Verb: verb, State: rv.State})
		}
		slices.SortStableFunc(d.Posts, func(a, b Post) int { return strings.Compare(a.Time, b.Time) })
		if d.Files, err = p.Files(ctx, n); err != nil {
			d.Files = []platform.PRFile{}
		}
		if run, ok := p.ci.latest(pr.Head); ok {
			d.CI = &run
		}
	}
	return d, nil
}

// NewIssue opens an issue as you.
func (p *Platform) NewIssue(ctx context.Context, title, body string, labels []string) (int, error) {
	return p.create(ctx, Owner, strings.TrimSpace(title), body, labels, nil)
}

// NewPR opens a PR as you, from a branch into main.
func (p *Platform) NewPR(ctx context.Context, title, body, head string) (int, error) {
	pr, err := p.openPR(ctx, Owner, strings.TrimSpace(title), body, head, "main", false)
	return pr.Number, err
}

// CommentAs comments on issue or PR n as you.
func (p *Platform) CommentAs(ctx context.Context, n int, body string) error {
	if err := p.comment(ctx, n, Owner, body); err != nil {
		return err
	}
	p.event(platform.IssueCommented, n, platform.Event{Text: body})
	return nil
}

// SetState closes or reopens issue or PR n, as you.
func (p *Platform) SetState(ctx context.Context, n int, open bool) error {
	r, err := p.get(ctx, n)
	if err != nil {
		return err
	}
	if r.Merged {
		return errors.New("a merged pull request stays merged")
	}
	state := map[bool]string{true: "open", false: "closed"}[open]
	if r.State == state {
		return nil
	}
	if err := p.setState(ctx, n, state, Owner); err != nil {
		return err
	}
	switch {
	case open && !r.PR:
		p.event(platform.IssueReopened, n, platform.Event{})
	case !open && r.PR:
		p.event(platform.PRClosed, n, platform.Event{})
	case !open:
		p.event(platform.IssueClosed, n, platform.Event{})
	}
	return nil
}

// SetLabels sets issue n's labels, as you.
func (p *Platform) SetLabels(ctx context.Context, n int, labels []string) error {
	if _, err := p.get(ctx, n); err != nil {
		return err
	}
	clean := []string{}
	for _, l := range labels {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(clean, l) {
			clean = append(clean, l)
		}
	}
	if _, err := p.db.ExecContext(ctx, "UPDATE issues SET labels = ?, updated = ? WHERE number = ?", jsonOf(clean), stamp(), n); err != nil {
		return err
	}
	p.event(platform.IssueLabeled, n, platform.Event{Labels: clean})
	return nil
}

// Review reviews PR n as you: approve, request changes, or comment.
func (p *Platform) Review(ctx context.Context, n int, state, body string) error {
	state = strings.ToUpper(state)
	if state != "APPROVED" && state != "CHANGES_REQUESTED" && state != "COMMENTED" {
		return errors.New("a review approves, requests changes, or comments")
	}
	if state != "APPROVED" && strings.TrimSpace(body) == "" {
		return errors.New("say what to change")
	}
	r, err := p.getPR(ctx, n)
	if err != nil {
		return err
	}
	if err := p.review(ctx, n, Owner, state, body); err != nil {
		return err
	}
	p.event(platform.PRReviewSubmitted, n, platform.Event{State: strings.ToLower(state), Text: body, SHA: r.HeadSHA})
	return nil
}

// MergeAs merges PR n as you, whatever its CI says.
func (p *Platform) MergeAs(ctx context.Context, n int) error {
	r, err := p.getPR(ctx, n)
	if err != nil {
		return err
	}
	if _, err := p.merge(ctx, n, Owner, fmt.Sprintf("%s (#%d)", r.Title, n), ""); err != nil {
		return err
	}
	p.event(platform.PRClosed, n, platform.Event{Merged: true})
	return nil
}
