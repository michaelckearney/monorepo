package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
