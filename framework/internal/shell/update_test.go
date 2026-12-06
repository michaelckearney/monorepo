package shell

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.2.0", "1.1.9", true},
		{"1.10.0", "1.9.0", true},
		{"1.2.0", "1.2.0", false},
		{"1.1.0", "1.2.0", false},
		{"2.0.0", "1.0.0-dev.abc", true},
		{"x", "1.0.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

// TestReleases finds the newest release of this app's project among a
// monorepo's, and its asset's SHA-256 in the release's SHA256SUMS.
func TestReleases(t *testing.T) {
	asset := Asset("harness", runtime.GOOS, runtime.GOARCH)
	sum := strings.Repeat("ab", 32)
	var base string
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/m/releases":
			fmt.Fprintf(w, `[
				{"tag_name": "harbor/v9.0.0", "assets": []},
				{"tag_name": "harness/v1.3.0", "draft": true, "assets": []},
				{"tag_name": "harness/v1.2.0", "assets": [
					{"name": %q, "browser_download_url": "%s/a", "size": 5},
					{"name": "SHA256SUMS", "browser_download_url": "%s/sums"}]},
				{"tag_name": "harness/v1.1.0", "assets": []}]`, asset, base, base)
		case "/sums":
			fmt.Fprintf(w, "%s  other\n%s  %s\n", strings.Repeat("00", 32), sum, asset)
		case "/a":
			w.Write([]byte("hello"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer hs.Close()
	base = hs.URL
	r := &releases{repo: "o/m", project: "harness", client: hs.Client(), api: hs.URL}
	rel, err := r.Check(context.Background(), updater.CheckRequest{CurrentVersion: "1.1.0"})
	if err != nil || rel == nil {
		t.Fatalf("check: %v, %v", rel, err)
	}
	if rel.Version != "1.2.0" || rel.Artifact.Filename != asset || hex.EncodeToString(rel.Verification.Digest) != sum {
		t.Errorf("found %+v, %+v", rel, rel.Verification)
	}
	var b strings.Builder
	if err := r.Download(context.Background(), rel, &b, func(int64, int64) {}); err != nil || b.String() != "hello" {
		t.Errorf("download: %q, %v", b.String(), err)
	}
	if rel, err := r.Check(context.Background(), updater.CheckRequest{CurrentVersion: "1.2.0"}); rel != nil || err != nil {
		t.Errorf("an app already at the newest found %v, %v", rel, err)
	}
}

func TestBundle(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Harness.app/Contents/MacOS/harness": "/Applications/Harness.app",
		"/usr/local/bin/harness-desktop":                   "/usr/local/bin/harness-desktop",
	} {
		if got := bundle(exe); got != want {
			t.Errorf("bundle(%s) = %s, want %s", exe, got, want)
		}
	}
}

// TestSweepStaged removes stale staged versions and nothing else.
func TestSweepStaged(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{"wails-update-1", "wails-update-2", "Other.app"} {
		os.MkdirAll(filepath.Join(dir, name, "Harness.app"), 0o755)
	}
	os.Chtimes(filepath.Join(dir, "wails-update-1"), old, old)
	os.Chtimes(filepath.Join(dir, "Other.app"), old, old)
	sweepStaged(dir, time.Now().Add(-time.Hour))
	for name, want := range map[string]bool{"wails-update-1": false, "wails-update-2": true, "Other.app": true} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: there = %v, want %v", name, err == nil, want)
		}
	}
}
