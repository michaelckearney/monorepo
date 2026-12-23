package ci

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchReadsEveryPage(t *testing.T) {
	const digest = "sha256:e953cdb1ebac3049c559c1a38f8436bbd7d2098094a79b90dd481f5b9739bfb5"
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
		w.Write([]byte(`[{"tag_name":"a/v2.0.0","assets":[{"name":"a-desktop-linux-arm64","digest":"` + digest + `"}]}]`))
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
	// The site needs the GitHub digest in the catalog printed by ci releases.
	catalog, err := json.Marshal(got[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(catalog), `"digest":"`+digest+`"`) {
		t.Fatalf("missing release digest in %s", catalog)
	}
}
