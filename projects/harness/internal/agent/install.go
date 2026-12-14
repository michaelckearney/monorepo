package agent

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// Pin is an agent's CLI as this harness pins it: one version, and for
// Linux on each architecture (Go's names) a checksummed build. The
// harness downloads a build once, into its own folder, and mounts it
// read-only into the containers, so the session image has no agent in it.
type Pin struct {
	Version string
	Program string // the program's name in its folder
	Builds  map[string]Build
}

// Build is one download. Archive is a .tar.gz with the program at its
// root, named Member, or the program's own name if Member is empty;
// otherwise the download is the program itself.
type Build struct {
	URL, SHA256 string
	Archive     bool
	Member      string
}

// Path is the program's path under the agents folder, which is mounted at
// /agents in the containers.
func Path(r Runtime) string {
	p := r.Pin()
	return filepath.Join(r.Name(), p.Version, p.Program)
}

var installMu sync.Mutex

// Install makes sure the agent's pinned build is in the agents folder,
// downloading and checking it the first time.
func Install(ctx context.Context, agents string, r Runtime) error {
	installMu.Lock()
	defer installMu.Unlock()
	path := filepath.Join(agents, Path(r))
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	p := r.Pin()
	b, ok := p.Builds[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("%s %s has no build for linux/%s", r.Name(), p.Version, runtime.GOARCH)
	}
	dir := filepath.Dir(path)
	tmp := dir + ".tmp"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if b.Member == "" {
		b.Member = p.Program
	}
	if err := download(ctx, b, filepath.Join(tmp, p.Program)); err != nil {
		return fmt.Errorf("downloading %s %s: %w", r.Name(), p.Version, err)
	}
	return os.Rename(tmp, dir)
}

func download(ctx context.Context, b Build, dst string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.URL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", b.URL, resp.Status)
	}
	raw, err := os.CreateTemp(filepath.Dir(dst), "download-")
	if err != nil {
		return err
	}
	defer os.Remove(raw.Name())
	defer raw.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(raw, h), resp.Body); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != b.SHA256 {
		return fmt.Errorf("%s: checksum %s, want %s", b.URL, got, b.SHA256)
	}
	if _, err := raw.Seek(0, 0); err != nil {
		return err
	}
	var src io.Reader = raw
	if b.Archive {
		gz, err := gzip.NewReader(raw)
		if err != nil {
			return err
		}
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err != nil {
				return fmt.Errorf("%s: no %s in the archive: %v", b.URL, b.Member, err)
			}
			if filepath.Clean(hdr.Name) == b.Member {
				break
			}
		}
		src = tr
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
