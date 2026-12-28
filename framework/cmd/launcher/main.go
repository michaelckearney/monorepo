// Command launcher supervises one app on one host. It keeps the selected
// release series independent of the user's files.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Settings are the launcher's, set by tests.
var (
	api       = "https://api.github.com"
	checkEach = 5 * time.Minute
	settle    = 3 * time.Minute // how long a new runtime must stay up to count as good
	idleEach  = 30 * time.Second
)

type host = managed.Host

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := command(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

type launcher struct {
	host host
	dir  string // one folder per version, and good and bad
}

func (l *launcher) bin(v string) string { return filepath.Join(l.dir, v, l.host.Project) }

// serve runs the runtime until ctx ends, switching to newer releases and
// back from bad ones. Its result is the exit code.
func (l *launcher) serve(ctx context.Context) int {
	for {
		v, err := l.pick(ctx)
		if err != nil {
			log.Print(err)
			return 1
		}
		log.Printf("running the runtime %s", v)
		code, next := l.run(ctx, v)
		switch {
		case ctx.Err() != nil:
			return 0
		case next:
			continue
		default:
			return code
		}
	}
}

// run runs one version. next is whether to pick a version again: a newer
// release is out, or this one failed before it settled.
func (l *launcher) run(ctx context.Context, v string) (code int, next bool) {
	cmd := exec.Command(l.bin(v), "serve")
	cmd.Env = append(os.Environ(), "DESKTOP_DATA_DIR="+filepath.Join(filepath.Dir(l.dir), "data"), "DESKTOP_TOKEN_FILE="+filepath.Join(filepath.Dir(l.dir), "token"), "DESKTOP_ADDRESS="+fmt.Sprintf("127.0.0.1:%d", l.host.Port))
	cmd.Env = append(cmd.Env, "DESKTOP_INSTANCE="+l.host.Instance)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		log.Printf("starting %s: %v", v, err)
		return 1, l.markBad(v)
	}
	exited := make(chan int, 1)
	go func() {
		cmd.Wait()
		exited <- cmd.ProcessState.ExitCode()
	}()
	started := time.Now()
	l.status(v, "Starting")
	defer l.status(v, "Stopped")
	settled := time.After(settle)
	ready := time.NewTicker(time.Second)
	defer ready.Stop()
	check := time.NewTicker(checkEach)
	defer check.Stop()
	newer := ""
	for {
		select {
		case <-ctx.Done():
			cmd.Process.Signal(syscall.SIGTERM)
			return <-exited, false
		case code := <-exited:
			if time.Since(started) < settle {
				log.Printf("the runtime %s exited with %d within %s of starting", v, code, settle)
				return code, l.markBad(v)
			}
			return code, false
		case <-ready.C:
			if l.healthy(v) {
				l.status(v, "Running")
				ready.Stop()
			}
		case <-settled:
			if !l.healthy(v) {
				cmd.Process.Signal(syscall.SIGTERM)
				<-exited
				return 1, l.markBad(v)
			}
			os.WriteFile(filepath.Join(l.dir, "good"), []byte(v), 0o644)
		case <-check.C:
			if newer == "" {
				if n, err := l.newest(ctx); err == nil && n != v && !l.isBad(n) && newerThan(n, v) {
					if err := l.fetch(ctx, n); err != nil {
						log.Print(err)
						continue
					}
					newer = n
					l.status(v, "Waiting for active work before updating to "+n)
					log.Printf("the runtime %s is out; switching once the sessions running end", n)
					// The runtime starts no new session from here, so the
					// running ones end: a busy harness would otherwise
					// never be idle.
					if !l.request("POST", "drain") {
						newer = ""
						continue
					}
					check.Reset(idleEach)
				}
			}
			if newer != "" && l.idle() {
				cmd.Process.Signal(syscall.SIGTERM)
				<-exited
				return 0, true
			}
		}
	}
}

// markBad records a version that failed, unless it is the last good one,
// which is all there is to go back to. Its result is whether there is
// another version to try.
func (l *launcher) markBad(v string) bool {
	if l.good() == v {
		return false
	}
	f, err := os.OpenFile(filepath.Join(l.dir, "bad"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		fmt.Fprintln(f, v)
		f.Close()
	}
	log.Printf("marked %s bad; going back to %s", v, l.good())
	return l.good() != ""
}

func (l *launcher) good() string {
	b, _ := os.ReadFile(filepath.Join(l.dir, "good"))
	return strings.TrimSpace(string(b))
}

func (l *launcher) isBad(v string) bool {
	b, _ := os.ReadFile(filepath.Join(l.dir, "bad"))
	return slices.Contains(strings.Fields(string(b)), v)
}

// pick is the version to run: the newest release under the major, unless
// it is bad, and downloaded. With GitHub out of reach it is the last good
// version.
func (l *launcher) pick(ctx context.Context) (string, error) {
	v, err := l.newest(ctx)
	if err == nil && !l.isBad(v) {
		if err = l.fetch(ctx, v); err == nil {
			return v, nil
		}
	}
	if g := l.good(); g != "" {
		if err != nil {
			log.Printf("%v; running %s, the last good version", err, g)
		}
		return g, nil
	}
	if err == nil {
		err = fmt.Errorf("%s is marked bad, and no version is good yet", v)
	}
	return "", err
}

// idle is whether the runtime has no session running, as its REST API
// says. A runtime that does not answer is not idle.
func (l *launcher) request(method, path string) bool {
	token, err := os.ReadFile(filepath.Join(filepath.Dir(l.dir), "token"))
	if err != nil {
		return false
	}
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/desktop/%s", l.host.Port, path), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+string(token))
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (l *launcher) idle() bool { return l.request("GET", "idle") }
func (l *launcher) healthy(v string) bool {
	return l.request("GET", "ready?version="+strings.TrimPrefix(v, "v"))
}

func (l *launcher) status(v, state string) {
	if err := managed.Save(filepath.Join(l.dir, "status"), managed.Status{Host: l.host, Version: v, State: state}); err != nil {
		log.Print(err)
	}
}

// newest selects only the explicitly chosen series.
func (l *launcher) newest(ctx context.Context) (string, error) {
	major := l.host.Major
	rels, err := l.releases(ctx)
	if err != nil {
		return "", err
	}
	best := ""
	for _, r := range rels {
		v, ok := strings.CutPrefix(r.Tag, l.host.Project+"/")
		if ok && !r.Draft && !r.Prerelease && parse(v) != nil && parse(v)[0] == major && (best == "" || newerThan(v, best)) {
			for _, a := range r.Assets {
				if a.Name == l.host.Project+"-runtime-"+runtime.GOOS+"-"+runtime.GOARCH {
					best = v
					break
				}
			}
		}
	}
	if best == "" {
		return "", fmt.Errorf("no %s/v%d release yet", l.host.Project, major)
	}
	return best, nil
}

type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func (l *launcher) releases(ctx context.Context) ([]release, error) {
	body, err := get(ctx, api+"/repos/"+l.host.Repo+"/releases?per_page=100")
	if err != nil {
		return nil, err
	}
	var rels []release
	return rels, json.Unmarshal(body, &rels)
}

// fetch downloads a version's runtime for this host, unless it is there.
func (l *launcher) fetch(ctx context.Context, v string) error {
	if _, err := os.Stat(l.bin(v)); err == nil {
		return nil
	}
	rels, err := l.releases(ctx)
	if err != nil {
		return err
	}
	name := l.host.Project + "-runtime-" + runtime.GOOS + "-" + runtime.GOARCH
	for _, r := range rels {
		if r.Tag != l.host.Project+"/"+v {
			continue
		}
		for _, a := range r.Assets {
			if a.Name != name {
				continue
			}
			want, ok := strings.CutPrefix(a.Digest, "sha256:")
			if !ok {
				return fmt.Errorf("%s/%s: %s has no SHA-256", l.host.Project, v, name)
			}
			data, err := get(ctx, a.URL)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			if got := hex.EncodeToString(sum[:]); got != want {
				return fmt.Errorf("%s/%s: %s has SHA-256 %s, want %s", l.host.Project, v, name, got, want)
			}
			dir := filepath.Join(l.dir, v)
			tmp := dir + ".tmp"
			os.RemoveAll(tmp)
			if err := os.MkdirAll(tmp, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(tmp, l.host.Project), data, 0o755); err != nil {
				return err
			}
			return os.Rename(tmp, dir)
		}
		return fmt.Errorf("%s/%s has no %s", l.host.Project, v, name)
	}
	return fmt.Errorf("no release %s/%s", l.host.Project, v)
}

func get(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// parse reads v<major>.<minor>.<patch>.
func parse(v string) []int {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 || !strings.HasPrefix(v, "v") {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return nil
		}
		out[i] = n
	}
	return out
}

func newerThan(a, b string) bool {
	pa, pb := parse(a), parse(b)
	if pa == nil || pb == nil {
		return false
	}
	return slices.Compare(pa, pb) > 0
}
