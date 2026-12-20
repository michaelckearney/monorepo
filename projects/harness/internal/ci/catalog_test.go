package ci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchReadsEveryPage(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("Authorization is %q", r.Header.Get("Authorization"))
		}
		if r.URL.Query().Get("page") == "" {
			w.Header().Set("Link", `<`+srv.URL+`/repos/o/r/releases?per_page=100&page=2>; rel="next", <x>; rel="last"`)
			w.Write([]byte(`[{"tag_name":"a/v1.0.0"}]`))
			return
		}
		w.Write([]byte(`[{"tag_name":"a/v2.0.0"}]`))
	}))
	defer srv.Close()
	old := releasesAPI
	releasesAPI = srv.URL
	defer func() { releasesAPI = old }()
	got, err := fetchReleases(context.Background(), "o/r", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Tag != "a/v2.0.0" {
		t.Fatalf("got %+v", got)
	}
}
