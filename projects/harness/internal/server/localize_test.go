package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
)

// hostGit is a Git platform that hosts one file, at shot.
type hostGit struct {
	platform.Git
}

const shot = "https://github.com/user-attachments/assets/abc"

func (hostGit) Download(_ context.Context, link string) ([]byte, string, error) {
	if link != shot && !strings.HasSuffix(link, "-shot.png") {
		return nil, "", platform.ErrNotOurs
	}
	return []byte("\x89PNG"), "image/png", nil
}

func TestLocalize(t *testing.T) {
	clone := t.TempDir()
	os.MkdirAll(filepath.Join(clone, ".git", "info"), 0o755)
	s := newRace(t).s
	s.git = hostGit{}
	s.artifacts = artifacts.Disk{Root: t.TempDir()}
	sess := &Session{Clone: clone, Task: &Task{Item: &Item{Issue: 171}}}
	if err := s.prepareFiles(context.Background(), sess, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer sess.view.Close()

	got := s.localize(context.Background(), sess, "Now:\n\n![Before: the list]("+shot+")\n\nSee "+shot+" and https://example.com/x.png.")
	local := "/work/.harness/files/"
	if strings.Contains(got, shot) || strings.Count(got, local) != 2 || !strings.Contains(got, "https://example.com/x.png") {
		t.Fatalf("localized text: %q", got)
	}
	name := strings.TrimPrefix(strings.Fields(strings.SplitN(got, local, 2)[1])[0], "")
	name = strings.TrimSuffix(name, ")")
	if name != "issues/171/description/abc.png" {
		t.Fatalf("file name %q", name)
	}
	if data, err := s.readFile(context.Background(), sess, filepath.Join(filesDir, name)); err != nil || string(data) != "\x89PNG" {
		t.Fatalf("downloaded file: %q %v", data, err)
	}
	if ex, _ := os.ReadFile(filepath.Join(clone, ".git", "info", "exclude")); !strings.Contains(string(ex), "/.harness/files/") {
		t.Fatalf("exclude: %q", ex)
	}
}

// A file whose name already starts with its hash, as the harness names
// what it uploads, keeps one hash, not two.
func TestLocalizeNamesOnce(t *testing.T) {
	clone := t.TempDir()
	os.MkdirAll(filepath.Join(clone, ".git", "info"), 0o755)
	s := newRace(t).s
	s.git = hostGit{}
	s.artifacts = artifacts.Disk{Root: t.TempDir()}
	sess := &Session{Clone: clone, Task: &Task{Item: &Item{Issue: 171}}}
	if err := s.prepareFiles(context.Background(), sess, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer sess.view.Close()
	sum := sha256.Sum256([]byte("\x89PNG"))
	prefix := hex.EncodeToString(sum[:6]) + "-"
	got := s.localize(context.Background(), sess, "https://github.com/o/r/raw/harness-attachments/"+prefix+"shot.png")
	if want := "/work/.harness/files/issues/171/description/" + prefix + "shot.png"; got != want {
		t.Fatalf("localized %q, not %q", got, want)
	}
}
