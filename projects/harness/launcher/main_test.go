package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeGitHub serves repo.yaml and releases whose runtimes are shell
// scripts.
func fakeGitHub(t *testing.T, scripts map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/raw/alex/sample/main/repo.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("# the sample\nversion: 1\nbots: {}\n"))
	})
	mux.HandleFunc("/api/repos/alex/sample/releases", func(w http.ResponseWriter, r *http.Request) {
		var rels []map[string]any
		for v, script := range scripts {
			sum := sha256.Sum256([]byte(script))
			rels = append(rels, map[string]any{"tag_name": "harness/" + v, "assets": []map[string]string{{
				"name":                 "harness-runtime-" + runtime.GOOS + "-" + runtime.GOARCH,
				"browser_download_url": srv.URL + "/asset/" + v,
				"digest":               "sha256:" + hex.EncodeToString(sum[:]),
			}}})
		}
		rels = append(rels, map[string]any{"tag_name": "harbor/v9.0.0"}, map[string]any{"tag_name": "harness/v2.0.0"})
		json.NewEncoder(w).Encode(rels)
	})
	mux.HandleFunc("/asset/{v}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(scripts[r.PathValue("v")]))
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	api, raw = srv.URL+"/api", srv.URL+"/raw"
}

func TestPickTheNewestUnderTheMajor(t *testing.T) {
	fakeGitHub(t, map[string]string{"v1.2.0": "#!/bin/sh\n", "v1.10.0": "#!/bin/sh\n", "v1.9.3": "#!/bin/sh\n"})
	l := &launcher{host: host{Repo: "alex/sample"}, dir: t.TempDir()}
	v, err := l.pick(context.Background())
	if err != nil || v != "v1.10.0" {
		t.Fatalf("pick = %q, %v; want v1.10.0", v, err)
	}
	if _, err := os.Stat(l.bin(v)); err != nil {
		t.Fatal(err)
	}
}

func TestABadReleaseGoesBackToTheLastGoodOne(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the runtimes are shell scripts")
	}
	fakeGitHub(t, map[string]string{
		"v1.0.0": "#!/bin/sh\necho good > \"$0.ran\"\nexec sleep 60\n",
		"v1.1.0": "#!/bin/sh\nexit 3\n",
	})
	settle = 2 * time.Second
	l := &launcher{host: host{Repo: "alex/sample"}, dir: t.TempDir()}
	if err := l.fetch(context.Background(), "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(l.dir, "good"), []byte("v1.0.0"), 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	go func() { done <- l.serve(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(l.bin("v1.0.0") + ".ran"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the launcher did not go back to v1.0.0")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !l.isBad("v1.1.0") {
		t.Error("v1.1.0 is not marked bad")
	}
	cancel()
	<-done
}

func TestNewerThan(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"v1.10.0", "v1.9.0", true}, {"v1.0.0", "v1.0.0", false}, {"v1.0.1", "v1.1.0", false}, {"junk", "v1.0.0", false}} {
		if got := newerThan(c.a, c.b); got != c.want {
			t.Errorf("newerThan(%s, %s) = %v", c.a, c.b, got)
		}
	}
}
