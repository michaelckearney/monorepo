// Package github is the Issues and Git adapters for GitHub, over its REST
// API, as a GitHub App. The harness polls it for what changed.
package github

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Client talks to one repository. API is https://api.github.com unless
// harness.yaml says otherwise; Remote is https://github.com.
type Client struct {
	API, Remote, Repo string
	// Uploads is where files are attached; by default uploads. and
	// Remote's host, such as https://uploads.github.com.
	Uploads string
	Secret  platform.Secret
	HTTP    *http.Client

	mu     sync.Mutex
	repoID int64  // the repository's id, which attaching a file names
	login  string // the App's bot, to tell the harness's own events apart
	tok    string // the installation token, until tokExp
	tokExp time.Time
	// seen is each GET's last answer, by path, with its ETag: asked again,
	// GitHub answers "not modified" when it has not changed, which does
	// not count against the hourly limit.
	seen map[string]answer
}

type answer struct {
	etag string
	body []byte
}

// seenMax is how many answers the client keeps; past it, it starts over.
const seenMax = 2000

func New(api, remote, repo string, secret platform.Secret) *Client {
	if api == "" {
		api = "https://api.github.com"
	}
	if remote == "" {
		remote = "https://github.com"
	}
	return &Client{API: strings.TrimRight(api, "/"), Remote: strings.TrimRight(remote, "/"), Repo: repo,
		Secret: secret, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.API+path, body)
	if err != nil {
		return err
	}
	token, err := c.token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	get := method == "GET"
	c.mu.Lock()
	last, ok := c.seen[path]
	c.mu.Unlock()
	if get && ok {
		req.Header.Set("If-None-Match", last.etag)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	switch {
	case get && ok && resp.StatusCode == http.StatusNotModified:
		raw = last.body
	case get && resp.StatusCode == http.StatusOK && resp.Header.Get("ETag") != "":
		c.mu.Lock()
		if c.seen == nil || len(c.seen) >= seenMax {
			c.seen = map[string]answer{}
		}
		c.seen[path] = answer{resp.Header.Get("ETag"), raw}
		c.mu.Unlock()
	case resp.StatusCode >= 300:
		return fmt.Errorf("github %s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) repo() string { return "/repos/" + c.Repo }

type ghUser struct {
	Login string `json:"login"`
}

type ghIssue struct {
	Number      int       `json:"number"`
	HTMLURL     string    `json:"html_url"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	User        ghUser    `json:"user"`
	CreatedAt   time.Time `json:"created_at"`
	PullRequest *struct{} `json:"pull_request"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

func (i ghIssue) issue() platform.Issue {
	out := platform.Issue{Number: i.Number, URL: i.HTMLURL, Title: i.Title, Body: i.Body, State: i.State, IsPR: i.PullRequest != nil,
		User: i.User.Login, Created: i.CreatedAt}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	return out
}

func (c *Client) CreateIssue(ctx context.Context, title, body string, labels []string) (platform.Issue, error) {
	var out ghIssue
	in := map[string]any{"title": title, "body": body}
	if len(labels) > 0 {
		in["labels"] = labels
	}
	err := c.do(ctx, "POST", c.repo()+"/issues", in, &out)
	return out.issue(), err
}

func (c *Client) GetIssue(ctx context.Context, number int) (platform.Issue, error) {
	var out ghIssue
	if err := c.do(ctx, "GET", fmt.Sprintf("%s/issues/%d", c.repo(), number), nil, &out); err != nil {
		return platform.Issue{}, err
	}
	is := out.issue()
	var err error
	is.Comments, err = c.PRComments(ctx, number)
	return is, err
}

// PRComments reads conversation comments on a pull request. GitHub uses
// the issues endpoint for both kinds of conversation.
func (c *Client) PRComments(ctx context.Context, number int) ([]platform.Comment, error) {
	var cs []struct {
		Body      string    `json:"body"`
		User      ghUser    `json:"user"`
		CreatedAt time.Time `json:"created_at"`
	}
	if err := c.do(ctx, "GET", fmt.Sprintf("%s/issues/%d/comments", c.repo(), number), nil, &cs); err != nil {
		return nil, err
	}
	var comments []platform.Comment
	for _, cm := range cs {
		comments = append(comments, platform.Comment{User: cm.User.Login, Body: cm.Body, Time: cm.CreatedAt})
	}
	return comments, nil
}

// CloseIssue closes an issue. GitHub may be closing it at the same time,
// from a merged PR's "Closes #n", and then refuses this close: an issue
// that is closed either way is closed.
func (c *Client) CloseIssue(ctx context.Context, number int) error {
	err := c.do(ctx, "PATCH", fmt.Sprintf("%s/issues/%d", c.repo(), number), map[string]any{"state": "closed"}, nil)
	if err != nil {
		var now struct {
			State string `json:"state"`
		}
		if c.do(ctx, "GET", fmt.Sprintf("%s/issues/%d", c.repo(), number), nil, &now) == nil && now.State == "closed" {
			return nil
		}
	}
	return err
}

func (c *Client) SetLabels(ctx context.Context, number int, labels []string) error {
	return c.do(ctx, "PUT", fmt.Sprintf("%s/issues/%d/labels", c.repo(), number), map[string]any{"labels": labels}, nil)
}

func (c *Client) Comment(ctx context.Context, number int, body string) error {
	return c.do(ctx, "POST", fmt.Sprintf("%s/issues/%d/comments", c.repo(), number), map[string]any{"body": body}, nil)
}

func (c *Client) Search(ctx context.Context, query string) ([]platform.Issue, error) {
	var out struct {
		Items []ghIssue `json:"items"`
	}
	q := url.QueryEscape("repo:" + c.Repo + " " + query)
	if err := c.do(ctx, "GET", "/search/issues?q="+q, nil, &out); err != nil {
		return nil, err
	}
	var is []platform.Issue
	for _, i := range out.Items {
		is = append(is, i.issue())
	}
	return is, nil
}

var linkRe = regexp.MustCompile(`/(issues|pull)/(\d+)/?$`)

func (c *Client) ParseLink(link string) (int, bool) {
	if !strings.Contains(link, "/"+c.Repo+"/") {
		return 0, false
	}
	m := linkRe.FindStringSubmatch(link)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[2])
	return n, true
}

func (c *Client) CloneURL() string { return c.Remote + "/" + c.Repo + ".git" }

func (c *Client) SearchPRs(ctx context.Context, query string) ([]platform.Issue, error) {
	return c.Search(ctx, query)
}

func (c *Client) ParsePRLink(link string) (int, bool) {
	m := linkRe.FindStringSubmatch(link)
	if m == nil || m[1] != "pull" {
		return 0, false
	}
	return c.ParseLink(link)
}

func (c *Client) AuthHeader() (string, error) {
	token, err := c.token(context.Background())
	if err != nil {
		return "", err
	}
	return "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)), nil
}

type ghPull struct {
	Number  int    `json:"number"`
	NodeID  string `json:"node_id"`
	HTMLURL string `json:"html_url"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	State   string `json:"state"`
	Merged  bool   `json:"merged"`
	Draft   bool   `json:"draft"`
	Head    struct {
		SHA string `json:"sha"`
	} `json:"head"`
	MergeCommitSHA string    `json:"merge_commit_sha"`
	User           ghUser    `json:"user"`
	CreatedAt      time.Time `json:"created_at"`
}

func (p ghPull) pr() platform.PR {
	return platform.PR{Number: p.Number, URL: p.HTMLURL, Title: p.Title, Body: p.Body, State: p.State, Merged: p.Merged, Draft: p.Draft, Head: p.Head.SHA,
		MergeSHA: p.MergeCommitSHA, User: p.User.Login, Created: p.CreatedAt}
}

func (c *Client) OpenPR(ctx context.Context, title, body, head, base string, draft bool) (platform.PR, error) {
	var out ghPull
	err := c.do(ctx, "POST", c.repo()+"/pulls", map[string]any{"title": title, "body": body, "head": head, "base": base, "draft": draft}, &out)
	return out.pr(), err
}

func (c *Client) GetPR(ctx context.Context, number int) (platform.PR, error) {
	var out ghPull
	err := c.do(ctx, "GET", fmt.Sprintf("%s/pulls/%d", c.repo(), number), nil, &out)
	return out.pr(), err
}

func (c *Client) UpdatePR(ctx context.Context, number int, title, body string) error {
	return c.do(ctx, "PATCH", fmt.Sprintf("%s/pulls/%d", c.repo(), number), map[string]any{"title": title, "body": body}, nil)
}

func (c *Client) ClosePR(ctx context.Context, number int) error {
	return c.do(ctx, "PATCH", fmt.Sprintf("%s/pulls/%d", c.repo(), number), map[string]any{"state": "closed"}, nil)
}

func (c *Client) ReopenPR(ctx context.Context, number int) error {
	return c.do(ctx, "PATCH", fmt.Sprintf("%s/pulls/%d", c.repo(), number), map[string]any{"state": "open"}, nil)
}

func (c *Client) Files(ctx context.Context, number int) ([]platform.PRFile, error) {
	var out []struct {
		Filename  string `json:"filename"`
		Status    string `json:"status"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
		Patch     string `json:"patch"`
	}
	if err := c.do(ctx, "GET", fmt.Sprintf("%s/pulls/%d/files?per_page=100", c.repo(), number), nil, &out); err != nil {
		return nil, err
	}
	var fs []platform.PRFile
	for _, f := range out {
		fs = append(fs, platform.PRFile{Path: f.Filename, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions, Patch: f.Patch})
	}
	return fs, nil
}

// Approve approves as the owner. The GitHub App cannot approve its own PR.
func (c *Client) Approve(ctx context.Context, number int) error {
	token, err := c.Secret("owner_github_token")
	if err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]any{"event": "APPROVE"})
	req, err := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s%s/pulls/%d/reviews", c.API, c.repo(), number), bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("github: approving #%d: %s: %s", number, resp.Status, strings.TrimSpace(string(raw)))
	}
	return nil
}

// ReadyForReview takes the PR out of draft, which GitHub offers only in
// GraphQL.
func (c *Client) ReadyForReview(ctx context.Context, number int) error {
	var pr ghPull
	if err := c.do(ctx, "GET", fmt.Sprintf("%s/pulls/%d", c.repo(), number), nil, &pr); err != nil {
		return err
	}
	if !pr.Draft {
		return nil
	}
	q := map[string]any{
		"query":     "mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }",
		"variables": map[string]any{"id": pr.NodeID},
	}
	var out struct {
		Errors []struct{ Message string } `json:"errors"`
	}
	if err := c.do(ctx, "POST", "/graphql", q, &out); err != nil {
		return err
	}
	if len(out.Errors) > 0 {
		return fmt.Errorf("github graphql: %s", out.Errors[0].Message)
	}
	return nil
}

func (c *Client) RequestReview(ctx context.Context, number int, users []string) error {
	return c.do(ctx, "POST", fmt.Sprintf("%s/pulls/%d/requested_reviewers", c.repo(), number), map[string]any{"reviewers": users}, nil)
}

func (c *Client) Reviews(ctx context.Context, number int) ([]platform.Review, error) {
	var out []struct {
		User        ghUser    `json:"user"`
		State       string    `json:"state"`
		Body        string    `json:"body"`
		SubmittedAt time.Time `json:"submitted_at"`
	}
	if err := c.do(ctx, "GET", fmt.Sprintf("%s/pulls/%d/reviews?per_page=100", c.repo(), number), nil, &out); err != nil {
		return nil, err
	}
	var rs []platform.Review
	for _, r := range out {
		rs = append(rs, platform.Review{User: r.User.Login, State: r.State, Body: r.Body, Time: r.SubmittedAt})
	}
	return rs, nil
}

// Status is the commit's check runs, as GitHub Actions reports them: pending
// until every run has finished, failed if any did.
func (c *Client) Status(ctx context.Context, sha string) (platform.CI, error) {
	var out struct {
		TotalCount int `json:"total_count"`
		CheckRuns  []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			Output     struct {
				Title   string `json:"title"`
				Summary string `json:"summary"`
			} `json:"output"`
		} `json:"check_runs"`
	}
	if err := c.do(ctx, "GET", fmt.Sprintf("%s/commits/%s/check-runs?per_page=100", c.repo(), sha), nil, &out); err != nil {
		return platform.CI{}, err
	}
	if out.TotalCount == 0 {
		return platform.CI{State: "pending"}, nil
	}
	ci := platform.CI{State: "success"}
	var failed []string
	for _, r := range out.CheckRuns {
		switch {
		case r.Status != "completed":
			return platform.CI{State: "pending"}, nil
		case r.Conclusion == "success" || r.Conclusion == "neutral" || r.Conclusion == "skipped":
		default:
			ci.State = "failure"
			why := strings.TrimSpace(r.Output.Title + "\n" + r.Output.Summary)
			failed = append(failed, strings.TrimSpace(r.Name+": "+r.Conclusion+"\n"+why))
		}
	}
	ci.Description = strings.Join(failed, "\n\n")
	return ci, nil
}

func (c *Client) Merge(ctx context.Context, number int, title, sha string) (string, error) {
	var out struct {
		SHA string `json:"sha"`
	}
	err := c.do(ctx, "PUT", fmt.Sprintf("%s/pulls/%d/merge", c.repo(), number),
		map[string]any{"merge_method": "squash", "commit_title": title, "sha": sha}, &out)
	return out.SHA, err
}

// FileURL is the file's link on github.com, which GitHub shows to anyone
// who can read the repository.
func (c *Client) FileURL(branch, path string) string {
	return c.Remote + "/" + c.Repo + "/raw/" + branch + "/" + path
}

// Attach uploads a file as an attachment, as dropping it into a comment
// does, to uploads.github.com, as `gh --attach` does. Its link is a
// user-attachments one. It uploads with the owner's token,
// owner_github_token: the endpoint refuses App installation tokens, write
// access or not, and only GitHub's own Apps may
// (https://github.com/cli/cli/issues/14309). The bot still writes what links it.
func (c *Client) Attach(ctx context.Context, name string, data []byte) (string, error) {
	c.mu.Lock()
	id := c.repoID
	c.mu.Unlock()
	if id == 0 {
		var r struct {
			ID int64 `json:"id"`
		}
		if err := c.do(ctx, "GET", c.repo(), nil, &r); err != nil {
			return "", err
		}
		id = r.ID
		c.mu.Lock()
		c.repoID = id
		c.mu.Unlock()
	}
	remote, err := url.Parse(c.Remote)
	if err != nil {
		return "", err
	}
	ctype := attachTypes[strings.ToLower(path.Ext(name))]
	if ctype == "" {
		ctype, _, _ = strings.Cut(http.DetectContentType(data), ";")
	}
	q := url.Values{"name": {name}, "content_type": {ctype}, "repository_id": {strconv.FormatInt(id, 10)}}
	target := remote.Scheme + "://uploads." + remote.Host + "/user-attachments/assets?" + q.Encode()
	if c.Uploads != "" {
		target = c.Uploads + "/user-attachments/assets?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "POST", target, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	token, err := c.Secret("owner_github_token")
	if err != nil {
		return "", fmt.Errorf("github: attaching %s needs owner_github_token: %w", name, err)
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("github: attaching %s: %s: %s", name, resp.Status, strings.TrimSpace(string(raw)))
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.URL == "" {
		return "", fmt.Errorf("github: attaching %s: no link in the answer: %s", name, strings.TrimSpace(string(raw)))
	}
	return out.URL, nil
}

// Download reads a file the repository holds, through the contents API, or
// an attachment on github.com, with the harness's token.
func (c *Client) Download(ctx context.Context, link string) ([]byte, string, error) {
	u, err := url.Parse(link)
	remote, _ := url.Parse(c.Remote)
	if err != nil || remote == nil || u.Host != remote.Host {
		return nil, "", platform.ErrNotOurs
	}
	path := strings.TrimPrefix(u.Path, remote.Path)
	target := ""
	if rest, ok := strings.CutPrefix(path, "/"+c.Repo+"/raw/"); ok {
		branch, file, ok := strings.Cut(rest, "/")
		if !ok {
			return nil, "", platform.ErrNotOurs
		}
		target = c.API + c.repo() + "/contents/" + file + "?ref=" + url.QueryEscape(branch)
	} else if strings.HasPrefix(path, "/user-attachments/") && !strings.HasSuffix(path, "/") {
		target = link
	} else {
		return nil, "", platform.ErrNotOurs
	}
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return nil, "", err
	}
	token, err := c.token(ctx)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github.raw")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("github: %s answered %s", link, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil {
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}

// attachTypes are the content types GitHub takes for an attachment, as gh
// sends them. Not the system's table: Debian's says audio/webm for .webm,
// which GitHub refuses.
var attachTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".svg": "image/svg+xml",
	".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
}
