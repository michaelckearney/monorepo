package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// A read GitHub has answered before asks whether it changed, and an
// unchanged answer, which costs nothing of the hourly limit, is the last one.
func TestReadsAskWhetherChanged(t *testing.T) {
	body, full := `{"number":7,"title":"one"}`, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		etag := `"` + body + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full++
		w.Header().Set("ETag", etag)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	c := New(srv.URL, "", "o/r", nil)
	c.tok, c.tokExp = "t", time.Now().Add(time.Hour)

	read := func() string {
		var out struct{ Title string }
		if err := c.do(context.Background(), "GET", "/repos/o/r/issues/7", nil, &out); err != nil {
			t.Fatal(err)
		}
		return out.Title
	}
	for range 3 {
		if got := read(); got != "one" {
			t.Fatalf("title %q", got)
		}
	}
	if full != 1 {
		t.Fatalf("GitHub answered in full %d times, not once", full)
	}
	body = `{"number":7,"title":"two"}`
	if got := read(); got != "two" || full != 2 {
		t.Fatalf("after a change: title %q, %d full answers", got, full)
	}
}

// The adapter's calls, against a GitHub that answers each as the REST API
// does: an issue, a search, a pull request, its checks, and its merge.
func TestIssuesPRsAndChecks(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		switch r.Method + " " + r.URL.Path {
		case "POST /repos/o/r/issues":
			fmt.Fprintf(w, `{"number":1,"html_url":"https://github.com/o/r/issues/1","title":%q,"state":"open","labels":[{"name":"agent:mock"}]}`, in["title"])
		case "GET /search/issues":
			w.Write([]byte(`{"items":[{"number":1,"title":"Fix it","state":"open"},{"number":2,"title":"Fix it","state":"open","pull_request":{}}]}`))
		case "POST /repos/o/r/pulls":
			fmt.Fprintf(w, `{"number":2,"title":%q,"state":"open","draft":%v,"head":{"sha":"abc"}}`, in["title"], in["draft"])
		case "GET /repos/o/r/commits/abc/check-runs":
			w.Write([]byte(`{"total_count":2,"check_runs":[{"name":"test","status":"completed","conclusion":"success"},{"name":"build","status":"completed","conclusion":"failure","output":{"title":"build failed"}}]}`))
		case "PUT /repos/o/r/pulls/2/merge":
			if in["merge_method"] != "squash" || in["sha"] != "abc" {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.Write([]byte(`{"sha":"def"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "", "o/r", nil)
	c.tok, c.tokExp = "t", time.Now().Add(time.Hour)
	ctx := context.Background()

	is, err := c.CreateIssue(ctx, "Fix it", "", []string{"agent:mock"})
	if err != nil || is.Number != 1 || is.Labels[0] != "agent:mock" {
		t.Fatalf("issue: %+v %v", is, err)
	}
	if n, ok := c.ParseLink(is.URL); !ok || n != 1 {
		t.Fatalf("link %s read back as %d %v", is.URL, n, ok)
	}
	found, err := c.Search(ctx, "is:open fix")
	if err != nil || len(found) != 2 || found[0].IsPR || !found[1].IsPR {
		t.Fatalf("search: %+v %v", found, err)
	}
	if want := "GET /search/issues?q=repo%3Ao%2Fr+is%3Aopen+fix"; calls[1] != want {
		t.Fatalf("search asked %s, not %s", calls[1], want)
	}
	pr, err := c.OpenPR(ctx, "Fix it", "", "fix", "main", true)
	if err != nil || pr.Number != 2 || !pr.Draft || pr.Head != "abc" {
		t.Fatalf("pr: %+v %v", pr, err)
	}
	ci, err := c.Status(ctx, "abc")
	if err != nil || ci.State != "failure" || !strings.Contains(ci.Description, "build failed") {
		t.Fatalf("checks: %+v %v", ci, err)
	}
	if sha, err := c.Merge(ctx, 2, "Fix it (#2)", "abc"); err != nil || sha != "def" {
		t.Fatalf("merge: %s %v", sha, err)
	}
}

// Attach uploads with the owner's token, since the endpoint refuses the
// App's, and names the repository by its id.
func TestAttachAsOwner(t *testing.T) {
	var auth, query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/o/r":
			w.Write([]byte(`{"id":42}`))
		case "POST /user-attachments/assets":
			auth, query = r.Header.Get("Authorization"), r.URL.RawQuery
			w.Write([]byte(`{"url":"https://github.com/user-attachments/assets/u1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "", "o/r", func(name string) (string, error) {
		if name != "owner_github_token" {
			return "", fmt.Errorf("no %s", name)
		}
		return "owner", nil
	})
	c.Uploads = srv.URL
	c.tok, c.tokExp = "app", time.Now().Add(time.Hour)
	link, err := c.Attach(context.Background(), "shot.png", []byte("\x89PNG"))
	if err != nil || link != "https://github.com/user-attachments/assets/u1" {
		t.Fatalf("attach: %q %v", link, err)
	}
	if auth != "Bearer owner" || !strings.Contains(query, "repository_id=42") || !strings.Contains(query, "content_type=image%2Fpng") {
		t.Fatalf("upload sent %q with %q", query, auth)
	}
	// A video goes as video/webm, whatever the system's table says.
	if _, err := c.Attach(context.Background(), "video.webm", []byte("\x1a\x45\xdf\xa3")); err != nil || !strings.Contains(query, "content_type=video%2Fwebm") {
		t.Fatalf("video upload sent %q: %v", query, err)
	}
}

// A bare user-attachments address, as text may mention, is no file.
func TestDownloadBareAttachments(t *testing.T) {
	c := New("", "", "o/r", nil)
	if _, _, err := c.Download(context.Background(), "https://github.com/user-attachments/assets/"); !errors.Is(err, platform.ErrNotOurs) {
		t.Fatalf("bare address: %v", err)
	}
}

// Closing an issue GitHub closed first, from a merged PR, is no error.
func TestCloseIssueClosedFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "PATCH /repos/o/r/issues/7":
			w.WriteHeader(http.StatusUnprocessableEntity)
			w.Write([]byte(`{"message":"Validation Failed"}`))
		case "GET /repos/o/r/issues/7":
			w.Write([]byte(`{"state":"closed"}`))
		case "PATCH /repos/o/r/issues/8":
			w.WriteHeader(http.StatusUnprocessableEntity)
		case "GET /repos/o/r/issues/8":
			w.Write([]byte(`{"state":"open"}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "", "o/r", func(string) (string, error) { return "", nil })
	c.tok, c.tokExp = "app", time.Now().Add(time.Hour)
	if err := c.CloseIssue(context.Background(), 7); err != nil {
		t.Fatalf("an issue closed first: %v", err)
	}
	if c.CloseIssue(context.Background(), 8) == nil {
		t.Fatal("an issue still open: no error")
	}
}

func TestPollReviewWithInlineFeedback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/issues/comments":
			fmt.Fprint(w, "[]")
		case "/repos/o/r/issues":
			fmt.Fprint(w, `[{"number":4,"state":"open","pull_request":{}}]`)
		case "/repos/o/r/pulls/4/reviews":
			fmt.Fprint(w, `[{"id":8,"user":{"login":"owner"},"body":"Please revise","state":"CHANGES_REQUESTED","commit_id":"abc","submitted_at":"2026-01-01T00:00:00Z"}]`)
		case "/repos/o/r/pulls/4/reviews/8/comments":
			fmt.Fprint(w, `[{"id":12,"path":"x.go","line":21,"original_line":18,"original_commit_id":"abc","body":"Please keep the old name"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "", "o/r", nil)
	c.tok, c.tokExp = "t", time.Now().Add(time.Hour)
	events, err := c.Poll(context.Background(), time.Time{})
	if err != nil || len(events) != 1 {
		t.Fatalf("poll: %+v %v", events, err)
	}
	e := events[0]
	if e.Text != "Please revise" || e.SHA != "abc" || len(e.Inline) != 1 || e.Inline[0].Body != "Please keep the old name" || e.Inline[0].Line != 18 {
		t.Fatalf("review: %+v", e)
	}
}
