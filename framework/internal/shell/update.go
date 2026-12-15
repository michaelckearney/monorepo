package shell

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
)

// How often the shell looks for a new version of itself.
const checkEvery = time.Hour

// updates keeps the app up to date: it looks for a newer release, and once
// one is downloaded, checked, and staged, the page shows a banner saying so,
// with a button to restart, and the menu has Restart to Update.
// A build between releases, such as 0.5.0-dev.abc1234, or one with no
// repository to look in, never looks.
func (s *shell) updates() {
	if appstate.Releases == "" || appstate.Project == "" || appstate.Version == "" || strings.Contains(appstate.Version, "-") {
		return
	}
	if exe, err := os.Executable(); err == nil {
		sweepStaged(filepath.Dir(bundle(exe)), time.Now().Add(-checkEvery))
	}
	src := &releases{repo: appstate.Releases, project: appstate.Project, client: &http.Client{Timeout: time.Minute}}
	if err := s.app.Updater.Init(updater.Config{CurrentVersion: appstate.Version, Providers: []updater.Provider{src}}); err != nil {
		log.Printf("%s: updates: %v", s.o.Name, err)
		return
	}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		rel, err := s.app.Updater.Check(ctx)
		if err == nil && rel != nil {
			err = s.app.Updater.DownloadAndInstall(ctx)
			if err == nil {
				s.mu.Lock()
				s.update = rel.Version
				s.mu.Unlock()
				if s.restartItem != nil {
					s.restartItem.SetHidden(false)
					s.menu.Update()
				}
				s.emit("update", rel.Version)
				cancel()
				return
			}
		}
		cancel()
		if err != nil {
			log.Printf("%s: updates: %v", s.o.Name, err)
		}
		time.Sleep(checkEvery)
	}
}

// bundle is what an update replaces: the .app on macOS, else the binary.
func bundle(exe string) string {
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
		return exe[:i+len(".app")]
	}
	return exe
}

// sweepStaged removes the versions Wails staged beside the app, in
// wails-update-* folders, that were last changed before cutoff. Wails
// removes one only in the process that staged it, so each version
// downloaded but never restarted into was left there for good.
func sweepStaged(dir string, cutoff time.Time) {
	found, _ := filepath.Glob(filepath.Join(dir, "wails-update-*"))
	for _, p := range found {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() && fi.ModTime().Before(cutoff) {
			os.RemoveAll(p)
		}
	}
}

// restart swaps in the new version and starts it.
func (s *shell) restart() error {
	s.mu.Lock()
	ready := s.update != ""
	s.mu.Unlock()
	if !ready {
		return fmt.Errorf("no new version is ready")
	}
	return s.app.Updater.Restart(context.Background())
}

// releases is the app's releases on GitHub: those tagged <project>/v<x.y.z>
// in its repository. Wails' own GitHub source reads the repository's
// latest release, which in a monorepo is whichever project released last.
type releases struct {
	repo, project string
	client        *http.Client
	api           string // https://api.github.com, unless a test says
}

func (r *releases) Name() string { return "github:" + r.repo + ":" + r.project }

// Asset is the desktop app's asset for a platform, as harness build packs
// it: <project>-desktop-<os>-<arch>, a zip of the bundle on macOS, and an
// .exe on Windows.
func Asset(project, goos, goarch string) string {
	name := project + "-desktop-" + goos + "-" + goarch
	switch goos {
	case "darwin":
		return name + ".zip"
	case "windows":
		return name + ".exe"
	}
	return name
}

type ghRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

func (r *releases) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", url, resp.Status)
	}
	return resp, nil
}

func (r *releases) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	api := r.api
	if api == "" {
		api = "https://api.github.com"
	}
	resp, err := r.get(ctx, api+"/repos/"+r.repo+"/releases?per_page=100")
	if err != nil {
		return nil, err
	}
	var rels []ghRelease
	err = json.NewDecoder(resp.Body).Decode(&rels)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	asset := Asset(r.project, runtime.GOOS, runtime.GOARCH)
	var best *ghRelease
	bestVersion := req.CurrentVersion
	for i, rel := range rels {
		v, ok := strings.CutPrefix(rel.Tag, r.project+"/v")
		if !ok || rel.Draft || rel.Prerelease || !newer(v, bestVersion) {
			continue
		}
		best, bestVersion = &rels[i], v
	}
	if best == nil {
		return nil, nil
	}
	var file, sums string
	var size int64
	for _, a := range best.Assets {
		switch a.Name {
		case asset:
			file, size = a.URL, a.Size
		case "SHA256SUMS":
			sums = a.URL
		}
	}
	if file == "" || sums == "" {
		return nil, fmt.Errorf("%s has no %s with its SHA-256", best.Tag, asset)
	}
	digest, err := r.sum(ctx, sums, asset)
	if err != nil {
		return nil, err
	}
	return &updater.Release{
		Version:      bestVersion,
		Artifact:     updater.Artifact{Filename: asset, Size: size, Platform: runtime.GOOS, Arch: runtime.GOARCH},
		Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest},
		Metadata:     map[string]any{"url": file},
	}, nil
}

// sum is asset's SHA-256 from the release's SHA256SUMS.
func (r *releases) sum(ctx context.Context, url, asset string) ([]byte, error) {
	resp, err := r.get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return hex.DecodeString(f[0])
		}
	}
	return nil, fmt.Errorf("SHA256SUMS has no %s", asset)
}

func (r *releases) Download(ctx context.Context, rel *updater.Release, dst io.Writer, progress func(int64, int64)) error {
	url, _ := rel.Metadata["url"].(string)
	resp, err := r.get(ctx, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var n int64
	buf := make([]byte, 64<<10)
	for {
		k, rerr := resp.Body.Read(buf)
		if k > 0 {
			if _, err := dst.Write(buf[:k]); err != nil {
				return err
			}
			n += int64(k)
			progress(n, resp.ContentLength)
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// newer is whether version a, x.y.z, is after b.
func newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	if pa == nil {
		return false
	}
	if pb == nil {
		return true
	}
	for i := range 3 {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(v string) []int {
	f := strings.Split(v, ".")
	if len(f) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, s := range f {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil
		}
		out[i] = n
	}
	return out
}

// updateOp is the page's banner: which version is ready, or "", and
// {"restart": true} to restart to it.
func (s *shell) updateOp(args json.RawMessage) (any, error) {
	var a struct{ Restart bool }
	json.Unmarshal(args, &a)
	if a.Restart {
		return nil, s.restart()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update, nil
}
