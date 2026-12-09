package github

import (
	"context"
	"net/http"
	"net/http/httptest"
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
