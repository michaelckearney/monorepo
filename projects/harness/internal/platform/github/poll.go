package github

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Poll is what people did on the repository since a time: comments, closed
// issues and PRs, and reviews. It costs two requests, and two more for
// each PR or closed issue that changed. CI and pushes to main the control
// plane reads for itself. Polls overlap, so each event has an ID the
// control plane uses to skip one it has seen.
func (c *Client) Poll(ctx context.Context, since time.Time) ([]platform.Event, error) {
	self := c.self(ctx)
	q := url.QueryEscape(since.UTC().Format(time.RFC3339))
	var events []platform.Event

	var comments []struct {
		ID        int64     `json:"id"`
		Body      string    `json:"body"`
		User      ghUser    `json:"user"`
		CreatedAt time.Time `json:"created_at"`
		IssueURL  string    `json:"issue_url"`
		HTMLURL   string    `json:"html_url"`
	}
	if err := c.do(ctx, "GET", c.repo()+"/issues/comments?sort=created&direction=asc&per_page=100&since="+q, nil, &comments); err != nil {
		return nil, err
	}
	for _, cm := range comments {
		// since is when a comment was last updated: an edit is not news.
		if cm.CreatedAt.Before(since) {
			continue
		}
		n, _ := strconv.Atoi(cm.IssueURL[strings.LastIndex(cm.IssueURL, "/")+1:])
		kind := platform.IssueCommented
		if strings.Contains(cm.HTMLURL, "/pull/") {
			kind = platform.PRCommented
		}
		events = append(events, platform.Event{ID: fmt.Sprint("comment-", cm.ID), Kind: kind, Number: n, User: cm.User.Login,
			Text: cm.Body, Self: cm.User.Login == self, Link: cm.HTMLURL})
	}

	var changed []struct {
		ghIssue
		ClosedAt    *time.Time `json:"closed_at"`
		UpdatedAt   time.Time  `json:"updated_at"`
		StateReason string     `json:"state_reason"`
	}
	if err := c.do(ctx, "GET", c.repo()+"/issues?state=all&sort=updated&direction=asc&per_page=100&since="+q, nil, &changed); err != nil {
		return nil, err
	}
	for _, i := range changed {
		if i.PullRequest == nil {
			labels := []string{}
			for _, l := range i.Labels {
				labels = append(labels, l.Name)
			}
			at := i.UpdatedAt.UnixNano()
			events = append(events, platform.Event{ID: fmt.Sprint("labels-", i.Number, "-", at), Kind: platform.IssueLabeled, Number: i.Number, Labels: labels, Link: i.HTMLURL})
			// GitHub says an open issue was reopened; the harness reopens
			// none itself.
			if i.State == "open" && i.StateReason == "reopened" {
				events = append(events, platform.Event{ID: fmt.Sprint("reopened-", i.Number, "-", at), Kind: platform.IssueReopened, Number: i.Number, Link: i.HTMLURL})
			}
		}
		if i.ClosedAt != nil && !i.ClosedAt.Before(since) {
			var full struct {
				ClosedBy ghUser `json:"closed_by"`
			}
			if err := c.do(ctx, "GET", fmt.Sprintf("%s/issues/%d", c.repo(), i.Number), nil, &full); err != nil {
				return nil, err
			}
			e := platform.Event{ID: fmt.Sprint("closed-", i.Number, "-", i.ClosedAt.Unix()), Kind: platform.IssueClosed, Number: i.Number, Self: full.ClosedBy.Login == self, Link: i.HTMLURL}
			if i.PullRequest != nil {
				var pr struct {
					Merged   bool   `json:"merged"`
					MergedBy ghUser `json:"merged_by"`
				}
				if err := c.do(ctx, "GET", fmt.Sprintf("%s/pulls/%d", c.repo(), i.Number), nil, &pr); err != nil {
					return nil, err
				}
				e.Kind, e.Merged = platform.PRClosed, pr.Merged
				e.Self = e.Self || (pr.Merged && pr.MergedBy.Login == self)
			}
			events = append(events, e)
		}
		if i.PullRequest == nil {
			continue
		}
		var reviews []struct {
			ID          int64     `json:"id"`
			Body        string    `json:"body"`
			Commit      string    `json:"commit_id"`
			URL         string    `json:"html_url"`
			User        ghUser    `json:"user"`
			State       string    `json:"state"`
			SubmittedAt time.Time `json:"submitted_at"`
		}
		if err := c.do(ctx, "GET", fmt.Sprintf("%s/pulls/%d/reviews?per_page=100", c.repo(), i.Number), nil, &reviews); err != nil {
			return nil, err
		}
		for _, r := range reviews {
			if r.SubmittedAt.Before(since) {
				continue
			}
			event := platform.Event{ID: fmt.Sprint("review-", r.ID), Kind: platform.PRReviewSubmitted, Number: i.Number, State: strings.ToLower(r.State),
				User: r.User.Login, Self: r.User.Login == self, Link: r.URL, Text: r.Body, SHA: r.Commit}
			if !event.Self && event.State != "approved" {
				inline, err := c.inlineComments(ctx, i.Number, r.ID)
				if err != nil {
					return nil, err
				}
				event.Inline = inline
			}
			events = append(events, event)
		}
	}
	return events, nil
}

// A review's comments are on the diff, separate from PR conversation comments.
func (c *Client) inlineComments(ctx context.Context, pr int, review int64) ([]platform.ReviewComment, error) {
	var out []platform.ReviewComment
	for page := 1; ; page++ {
		var comments []struct {
			ID           int64  `json:"id"`
			Path         string `json:"path"`
			Body         string `json:"body"`
			Link         string `json:"html_url"`
			SHA          string `json:"original_commit_id"`
			Line         int    `json:"line"`
			OriginalLine int    `json:"original_line"`
		}
		path := fmt.Sprintf("%s/pulls/%d/reviews/%d/comments?per_page=100&page=%d", c.repo(), pr, review, page)
		if err := c.do(ctx, "GET", path, nil, &comments); err != nil {
			return nil, err
		}
		for _, cm := range comments {
			line := cm.Line
			if cm.OriginalLine != 0 {
				line = cm.OriginalLine
			}
			out = append(out, platform.ReviewComment{ID: cm.ID, Path: cm.Path, Body: cm.Body, Link: cm.Link, SHA: cm.SHA, Line: line})
		}
		if len(comments) < 100 {
			return out, nil
		}
	}
}
