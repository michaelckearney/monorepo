package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func serve(t *testing.T, body []byte) Build {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(body) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(body)
	return Build{URL: srv.URL, SHA256: hex.EncodeToString(sum[:]), Archive: true}
}

func TestDownloadUnpacksTheWholeArchive(t *testing.T) {
	dir := t.TempDir()
	b := serve(t, archive(t, map[string]string{"bin/codex": "main", "bin/codex-code-mode-host": "host"}))
	if err := download(context.Background(), b, dir, "bin/codex"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"bin/codex": "main", "bin/codex-code-mode-host": "host"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestDownloadRefusesAPathOutsideTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "in")
	os.Mkdir(dir, 0o755)
	b := serve(t, archive(t, map[string]string{"../escaped": "x"}))
	if err := download(context.Background(), b, dir, "bin/codex"); err == nil {
		t.Fatal("unpacked a file outside its folder")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escaped")); err == nil {
		t.Fatal("wrote outside its folder")
	}
}
