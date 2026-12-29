package backend

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitBlobDownload(t *testing.T) {
	// git hash-object --stdin for the seven bytes "weights", without a newline.
	const blob = "3ab313fff6f41bb35969cd359e9ddfb8033b3ac2"
	commit := strings.Repeat("a", 40)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			fmt.Fprintf(w, `{"sha":"%s","siblings":[{"rfilename":".gitattributes","size":7,"blobId":"%s"}]}`, commit, blob)
			return
		}
		fmt.Fprint(w, "weights")
	}))
	defer server.Close()
	h := hub{base: server.URL, cache: t.TempDir()}
	c := Config{ID: "example/model", Revision: commit}
	if _, _, err := h.download(t.Context(), c, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(h.repo(c.ID), "snapshots", commit, ".gitattributes"))
	if err != nil || string(data) != "weights" {
		t.Fatalf("cached file: %q, %v", data, err)
	}
}

func TestRevisionCache(t *testing.T) {
	commit := strings.Repeat("a", 40)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			fmt.Fprintf(w, `{"sha":"%s","siblings":[{"rfilename":"nested/weights","size":7,"lfs":{"sha256":"%x"}}]}`, commit, sha256.Sum256([]byte("weights")))
			return
		}
		calls++
		if r.Header.Get("Range") == "bytes=3-" {
			w.Header().Set("Content-Range", "bytes 3-6/7")
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "ghts")
			return
		}
		fmt.Fprint(w, "weights")
	}))
	defer server.Close()
	h := hub{base: server.URL, cache: t.TempDir()}
	c := Config{ID: "example/model", Revision: "main"}
	for i := 0; i < 2; i++ {
		hash, size, err := h.download(t.Context(), c, func(int64, int64) {})
		if err != nil || hash != commit || size != 7 {
			t.Fatalf("download: %s %d %v", hash, size, err)
		}
	}
	if calls != 1 {
		t.Fatal("downloaded an already cached file")
	}
	repo := h.repo(c.ID)
	blob := filepath.Join(repo, "blobs", fmt.Sprintf("%x", sha256.Sum256([]byte("weights"))))
	if err := os.Rename(blob, blob+".partial"); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(blob+".partial", 3); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.download(t.Context(), c, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.download(t.Context(), c, func(int64, int64) {}); !errors.Is(err, cachedCorrupt) {
		t.Fatalf("expected a repairable cache entry, got %v", err)
	}
	if _, _, err := h.transfer(t.Context(), c, func(int64, int64) {}, true); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatal("Expected one resumed request and one repair")
	}
	other := filepath.Join(repo, "snapshots", strings.Repeat("b", 40))
	if err := os.MkdirAll(other, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../blobs/"+filepath.Base(blob), filepath.Join(other, "weights")); err != nil {
		t.Fatal(err)
	}
	if err := h.remove(Model{Config: c, Commit: commit}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(blob); err != nil {
		t.Fatal("removed a shared blob")
	}
	if _, err := os.Stat(filepath.Join(repo, "snapshots", commit)); !os.IsNotExist(err) {
		t.Fatal("failed to remove the selected revision")
	}
}
