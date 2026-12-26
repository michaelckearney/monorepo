// Package artifacts implements the private file store and its CI catalogs.
package artifacts

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

type File = platform.Artifact

// Put hashes a stream before publishing it. Never trust names or bytes
// supplied by an agent or a remote registry as paths on the host.
func describe(name string, src io.ReadSeeker) (File, error) {
	if !fs.ValidPath(name) || name == "." || strings.Contains(name, "\\") {
		return File{}, fmt.Errorf("invalid artifact path %q", name)
	}
	h := sha256.New()
	n, err := io.Copy(h, src)
	if err != nil {
		return File{}, err
	}
	_, err = src.Seek(0, io.SeekStart)
	return File{Path: name, Size: n, Digest: fmt.Sprintf("%x", h.Sum(nil))}, err
}

var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var sha = regexp.MustCompile(`^[a-f0-9]{40}$`)

func Verify(f File) error {
	if !hashPattern.MatchString(f.Digest) || f.Size < 0 || !fs.ValidPath(f.Path) || f.Path == "." || strings.Contains(f.Path, "\\") {
		return fmt.Errorf("invalid artifact %q", f.Path)
	}
	return nil
}

func catalog(commit, project string) (string, error) {
	if !sha.MatchString(commit) || !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(project) {
		return "", fmt.Errorf("invalid CI identity %q %q", commit, project)
	}
	return "ci-" + commit + "-" + project, nil
}

type Disk struct{ Root string }

func atomic(name string, src io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, src)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}

func (d Disk) Put(ctx context.Context, name string, src io.ReadSeeker) (File, error) {
	f, err := describe(name, src)
	if err != nil {
		return f, err
	}
	return f, atomic(filepath.Join(d.Root, "blobs", f.Digest), src)
}
func (d Disk) Read(ctx context.Context, f File, dst io.Writer) error {
	if err := Verify(f); err != nil {
		return err
	}
	src, err := os.Open(filepath.Join(d.Root, "blobs", f.Digest))
	if err != nil {
		return err
	}
	defer src.Close()
	_, err = io.Copy(dst, src)
	return err
}
func (d Disk) PublishRun(ctx context.Context, commit, run, project string, files []File) error {
	key, err := catalog(commit, project)
	if err != nil {
		return err
	}
	b, err := json.Marshal(files)
	if err != nil {
		return err
	}
	return atomic(filepath.Join(d.Root, key), strings.NewReader(string(b)))
}
func (d Disk) Run(ctx context.Context, commit, project string) ([]File, error) {
	key, err := catalog(commit, project)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(d.Root, key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []File
	err = json.Unmarshal(b, &files)
	return files, err
}

// Materialize verifies a complete download before making it visible.
// The cache is keyed by digest, outside every workspace.
func Materialize(ctx context.Context, store platform.Artifacts, cache string, f File) (string, error) {
	if err := Verify(f); err != nil {
		return "", err
	}
	name := filepath.Join(cache, f.Digest)
	if info, err := os.Stat(name); err == nil && info.Size() == f.Size {
		return name, nil
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(cache, ".fetch-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	err = store.Read(ctx, f, io.MultiWriter(tmp, h))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	info, err := os.Stat(tmp.Name())
	if err != nil {
		return "", err
	}
	if info.Size() != f.Size || fmt.Sprintf("%x", h.Sum(nil)) != f.Digest {
		return "", fmt.Errorf("corrupt artifact %s", f.Path)
	}
	return name, os.Rename(tmp.Name(), name)
}
