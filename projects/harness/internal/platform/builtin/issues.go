package builtin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Issues and PRs share their numbers, as on GitHub. A link to one is a
// route of the app's pages: #/issues/<n> or #/repository/pulls/<n>.

// ErrNotFound is the answer for an issue or PR there is none of.
var ErrNotFound = errors.New("there is no such issue or pull request")

// IssueLink is the link to issue or PR n, on the app's pages.
func (p *Platform) IssueLink(n int) string {
	var pr bool
	p.db.QueryRow("SELECT pr FROM issues WHERE number = ?", n).Scan(&pr)
	if pr {
		return fmt.Sprintf("#/repository/pulls/%d", n)
	}
	return fmt.Sprintf("#/issues/%d", n)
}

var linkRe = regexp.MustCompile(`#/(?:issues|repository/pulls)/(\d+)/?$`)

func (p *Platform) ParseLink(link string) (int, bool) {
	m := linkRe.FindStringSubmatch(link)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func fromJSON(s string, v any) { json.Unmarshal([]byte(s), v) }

// row is an issue or a PR as stored.
type row struct {
	Number                        int
	PR                            bool
	Title, Body, User             string
	Created, Updated              string
	State, Closed, ClosedBy       string
	Labels                        []string
	Head, Base                    string
	Draft                         bool
	HeadSHA                       string
	Merged                        bool
	MergeSHA, MergedAt, Reviewers string
}

const rowCols = "number, pr, title, body, user, created, updated, state, closed, closed_by, labels, head, base, draft, head_sha, merged, merge_sha, merged_at, reviewers"

func scanRow(sc interface{ Scan(...any) error }) (row, error) {
	var r row
	var labels string
	err := sc.Scan(&r.Number, &r.PR, &r.Title, &r.Body, &r.User, &r.Created, &r.Updated, &r.State, &r.Closed, &r.ClosedBy,
		&labels, &r.Head, &r.Base, &r.Draft, &r.HeadSHA, &r.Merged, &r.MergeSHA, &r.MergedAt, &r.Reviewers)
	fromJSON(labels, &r.Labels)
	if r.Labels == nil {
		r.Labels = []string{}
	}
	return r, err
}

func (p *Platform) get(ctx context.Context, n int) (row, error) {
	r, err := scanRow(p.db.QueryRowContext(ctx, "SELECT "+rowCols+" FROM issues WHERE number = ?", n))
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("#%d: %w", n, ErrNotFound)
	}
	return r, err
}

func (p *Platform) issue(r row) platform.Issue {
	return platform.Issue{Number: r.Number, URL: p.IssueLink(r.Number), Title: r.Title, Body: r.Body, User: r.User,
		Created: parse(r.Created), State: r.State, Labels: r.Labels, IsPR: r.PR}
}

func (p *Platform) comments(ctx context.Context, n int) ([]platform.Comment, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT user, body, time FROM comments WHERE number = ? ORDER BY id", n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []platform.Comment{}
	for rows.Next() {
		var c platform.Comment
		var at string
		if err := rows.Scan(&c.User, &c.Body, &at); err != nil {
			return nil, err
		}
		c.Time = parse(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// create makes an issue, or a PR, by user, with the next number.
func (p *Platform) create(ctx context.Context, user, title, body string, labels []string, pr *row) (int, error) {
	if strings.TrimSpace(title) == "" {
		return 0, errors.New("give it a title")
	}
	if labels == nil {
		labels = []string{}
	}
	now := stamp()
	var head, base, headSHA string
	var draft bool
	isPR := pr != nil
	if isPR {
		head, base, draft, headSHA = pr.Head, pr.Base, pr.Draft, pr.HeadSHA
	}
	res, err := p.db.ExecContext(ctx, "INSERT INTO issues (pr, title, body, user, created, updated, labels, head, base, draft, head_sha) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		isPR, title, body, user, now, now, jsonOf(labels), head, base, draft, headSHA)
	if err != nil {
		return 0, err
	}
	n, _ := res.LastInsertId()
	p.touch()
	return int(n), nil
}

func (p *Platform) CreateIssue(ctx context.Context, title, body string, labels []string) (platform.Issue, error) {
	n, err := p.create(ctx, Bot, title, body, labels, nil)
	if err != nil {
		return platform.Issue{}, err
	}
	return p.GetIssue(ctx, n)
}

func (p *Platform) GetIssue(ctx context.Context, n int) (platform.Issue, error) {
	r, err := p.get(ctx, n)
	if err != nil {
		return platform.Issue{}, err
	}
	is := p.issue(r)
	is.Comments, err = p.comments(ctx, n)
	return is, err
}

// setState opens or closes an issue or PR, as by user.
func (p *Platform) setState(ctx context.Context, n int, state, user string) error {
	r, err := p.get(ctx, n)
	if err != nil {
		return err
	}
	if r.State == state || r.Merged {
		return nil
	}
	closed, by := "", ""
	if state == "closed" {
		closed, by = stamp(), user
	}
	_, err = p.db.ExecContext(ctx, "UPDATE issues SET state = ?, closed = ?, closed_by = ?, updated = ? WHERE number = ?", state, closed, by, stamp(), n)
	p.touch()
	return err
}

func (p *Platform) CloseIssue(ctx context.Context, n int) error {
	return p.setState(ctx, n, "closed", Bot)
}

func (p *Platform) comment(ctx context.Context, n int, user, body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("write something first")
	}
	if _, err := p.get(ctx, n); err != nil {
		return err
	}
	if _, err := p.db.ExecContext(ctx, "INSERT INTO comments (number, user, body, time) VALUES (?, ?, ?, ?)", n, user, body, stamp()); err != nil {
		return err
	}
	p.db.ExecContext(ctx, "UPDATE issues SET updated = ? WHERE number = ?", stamp(), n)
	p.touch()
	return nil
}

func (p *Platform) Comment(ctx context.Context, n int, body string) error {
	return p.comment(ctx, n, Bot, body)
}

// query is a search, in GitHub's words: is:issue, is:pr, is:open,
// is:closed, is:merged, label:<name>, merged:>=<time>, and words that the
// title or body must have. Other qualifiers are ignored.
type query struct {
	kind, state string
	merged      bool
	mergedSince time.Time
	labels      []string
	words       []string
}

func parseQuery(q string) query {
	var out query
	for _, f := range strings.Fields(q) {
		key, val, ok := strings.Cut(f, ":")
		if !ok {
			out.words = append(out.words, strings.ToLower(strings.Trim(f, `"`)))
			continue
		}
		switch key {
		case "is":
			switch val {
			case "issue", "pr":
				out.kind = val
			case "open", "closed":
				out.state = val
			case "merged":
				out.merged = true
			}
		case "label":
			out.labels = append(out.labels, strings.Trim(val, `"`))
		case "merged":
			if t, err := time.Parse(time.RFC3339, strings.TrimPrefix(val, ">=")); err == nil {
				out.mergedSince = t
			}
		}
	}
	return out
}

func (q query) match(r row) bool {
	switch {
	case q.kind == "issue" && r.PR, q.kind == "pr" && !r.PR:
		return false
	case q.state != "" && r.State != q.state:
		return false
	case q.merged && !r.Merged:
		return false
	case !q.mergedSince.IsZero() && (!r.Merged || parse(r.MergedAt).Before(q.mergedSince)):
		return false
	}
	for _, l := range q.labels {
		if !slices.Contains(r.Labels, l) {
			return false
		}
	}
	text := strings.ToLower(r.Title + "\n" + r.Body)
	for _, w := range q.words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// list is every issue and PR the query matches, newest first.
func (p *Platform) list(ctx context.Context, q string) ([]row, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT "+rowCols+" FROM issues ORDER BY number DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pq := parseQuery(q)
	var out []row
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		if pq.match(r) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (p *Platform) Search(ctx context.Context, q string) ([]platform.Issue, error) {
	rows, err := p.list(ctx, q)
	if err != nil {
		return nil, err
	}
	out := []platform.Issue{}
	for _, r := range rows {
		out = append(out, p.issue(r))
	}
	return out, nil
}

func (p *Platform) PRComments(ctx context.Context, number int) ([]platform.Comment, error) {
	return p.comments(ctx, number)
}

func (p *Platform) SearchPRs(ctx context.Context, query string) ([]platform.Issue, error) {
	return p.Search(ctx, query)
}

func (p *Platform) ParsePRLink(link string) (int, bool) {
	if !strings.Contains(link, "#/repository/pulls/") {
		return 0, false
	}
	return p.ParseLink(link)
}
