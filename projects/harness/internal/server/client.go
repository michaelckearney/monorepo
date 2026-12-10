package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/framework"
)

// InstallClient puts the harness client where the containers find it,
// <storage>/agents/harness/harness: a build for Linux, which the
// containers run, on this machine's architecture.
//
//   - On Linux it is this binary, the same build.
//   - Elsewhere, a released app downloads its own version's Linux runtime,
//     and checks it against the release's SHA256SUMS.
//   - A build between releases builds it from the source it was built
//     from, with Go.
func (s *Server) InstallClient(ctx context.Context) error {
	path := filepath.Join(s.host.Storage, "agents", "harness", "harness")
	if runtime.GOOS == "linux" {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(self)
		if err != nil {
			return err
		}
		return writeExec(path, data)
	}
	v := desktop.Version()
	if v != "" && !strings.Contains(v, "-") && desktop.Releases() != "" {
		if have, err := os.ReadFile(path + ".version"); err == nil && string(have) == v {
			return nil
		}
		if err := download(ctx, desktop.Releases(), "harness/v"+v, "harness-runtime-linux-"+runtime.GOARCH, path); err != nil {
			return fmt.Errorf("getting the bots' harness client: %w", err)
		}
		return os.WriteFile(path+".version", []byte(v), 0o644)
	}
	return BuildClient(path)
}

// BuildClient builds the harness client for Linux, from this source, with
// Go: what a build between releases, and the fixture, put in the
// containers.
func BuildClient(path string) error {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	if _, err := os.Stat(filepath.Join(root, "cli")); err != nil {
		return fmt.Errorf("the bots' harness client: this build is not a release, and its source is not at %s to build it from", root)
	}
	cmd := exec.Command("go", "build", "-o", path, "./cli")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building the bots' harness client: %v: %s", err, out)
	}
	return nil
}

func writeExec(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// download gets one asset of a GitHub release, checks it against the
// release's SHA256SUMS, and puts it at path.
func download(ctx context.Context, repo, tag, asset, path string) error {
	base := "https://github.com/" + repo + "/releases/download/" + tag + "/"
	client := &http.Client{Timeout: 10 * time.Minute}
	get := func(name string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", base+name, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("%s: %s", base+name, resp.Status)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 1<<30))
	}
	sums, err := get("SHA256SUMS")
	if err != nil {
		return err
	}
	want := ""
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[1] == asset {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("%s's SHA256SUMS lists no %s", tag, asset)
	}
	data, err := get(asset)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != want {
		return fmt.Errorf("%s from %s is not what its SHA256SUMS says", asset, tag)
	}
	return writeExec(path, data)
}
