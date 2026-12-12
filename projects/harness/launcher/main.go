// Command harness, as installed on a host, is the launcher: a small program
// that runs the right version of the harness's runtime and keeps it up to
// date, like nvm. It changes rarely; the runtime holds everything else.
//
// repo.yaml on main names the harness's major version. The launcher runs
// the newest release of the runtime under that major, harness/v<major>.*,
// downloaded from the repo's releases and checked against GitHub's SHA-256
// for it. While the runtime serves, the launcher looks for a newer release
// every few minutes. When there is one, it tells the runtime, which starts
// no new session, and it switches once the running ones end. A runtime
// that exits within its first minutes is marked bad and the launcher goes
// back to the last one that stayed up, so a bad release never stops the
// bots: revert it on main, and CI releases the revert as the next version.
//
// It reads ~/.harness/server/harness.yaml, as the runtime does, and keeps
// the runtimes in that folder too.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// Settings are the launcher's, set by tests.
var (
	api       = "https://api.github.com"
	raw       = "https://raw.githubusercontent.com"
	checkEach = 5 * time.Minute
	settle    = 3 * time.Minute // how long a new runtime must stay up to count as good
	idleEach  = 30 * time.Second
)

// host is what the launcher reads of harness.yaml. It reads leniently:
// the runtime checks the rest.
type host struct {
	Repo string `yaml:"repo"`
	Port int    `yaml:"port"`
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("harness: ")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	server := filepath.Join(home, ".harness", "server")
	h, err := readHost(server)
	if err != nil {
		log.Fatal(err)
	}
	l := &launcher{host: h, dir: filepath.Join(server, "runtimes")}
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 2 && os.Args[1] == "start" {
		os.Exit(l.serve(ctx))
	}
	// Anything else runs once, on the version start would run.
	v, err := l.pick(ctx)
	if err != nil {
		log.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, l.bin(v), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		log.Fatal(err)
	}
}

func readHost(dir string) (host, error) {
	data, err := os.ReadFile(filepath.Join(dir, "harness.yaml"))
	if err != nil {
		return host{}, fmt.Errorf("reading harness.yaml: %w", err)
	}
	var h host
	if err := yaml.Unmarshal(data, &h); err != nil {
		return host{}, fmt.Errorf("harness.yaml: %w", err)
	}
	if h.Repo == "" {
		return host{}, fmt.Errorf("harness.yaml: repo is needed")
	}
	return h, nil
}

type launcher struct {
	host host
	dir  string // ~/.harness/server/runtimes: one folder per version, and good and bad
}

func (l *launcher) bin(v string) string { return filepath.Join(l.dir, v, "harness") }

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
	cmd := exec.Command(l.bin(v), "start")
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
	settled := time.After(settle)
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
		case <-settled:
			os.WriteFile(filepath.Join(l.dir, "good"), []byte(v), 0o644)
		case <-check.C:
			if newer == "" {
				if n, err := l.newest(ctx); err == nil && n != v && !l.isBad(n) && newerThan(n, v) {
					if err := l.fetch(ctx, n); err != nil {
						log.Print(err)
						continue
					}
					newer = n
					log.Printf("the runtime %s is out; switching once the sessions running end", n)
					// The runtime starts no new session from here, so the
					// running ones end: a busy harness would otherwise
					// never be idle.
					cmd.Process.Signal(syscall.SIGUSR1)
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
func (l *launcher) idle() bool {
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/state", l.host.Port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var st struct {
		Tasks []struct {
			Band string `json:"band"`
		} `json:"tasks"`
	}
	if json.NewDecoder(resp.Body).Decode(&st) != nil {
		return false
	}
	for _, t := range st.Tasks {
		if t.Band == "running" {
			return false
		}
	}
	return true
}

var majorRe = regexp.MustCompile(`(?m)^version:\s*(\d+)\s*$`)

// newest is the newest release of the runtime under the major version
// repo.yaml on main names.
func (l *launcher) newest(ctx context.Context) (string, error) {
	body, err := get(ctx, raw+"/"+l.host.Repo+"/main/repo.yaml")
	if err != nil {
		return "", err
	}
	m := majorRe.FindSubmatch(body)
	if m == nil {
		return "", fmt.Errorf("repo.yaml on main names no version")
	}
	major, _ := strconv.Atoi(string(m[1]))
	rels, err := l.releases(ctx)
	if err != nil {
		return "", err
	}
	best := ""
	for _, r := range rels {
		v, ok := strings.CutPrefix(r.Tag, "harness/")
		if ok && parse(v) != nil && parse(v)[0] == major && (best == "" || newerThan(v, best)) {
			best = v
		}
	}
	if best == "" {
		return "", fmt.Errorf("no harness/v%d release yet", major)
	}
	return best, nil
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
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
	name := "harness-runtime-" + runtime.GOOS + "-" + runtime.GOARCH
	for _, r := range rels {
		if r.Tag != "harness/"+v {
			continue
		}
		for _, a := range r.Assets {
			if a.Name != name {
				continue
			}
			want, ok := strings.CutPrefix(a.Digest, "sha256:")
			if !ok {
				return fmt.Errorf("harness/%s: %s has no SHA-256", v, name)
			}
			data, err := get(ctx, a.URL)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			if got := hex.EncodeToString(sum[:]); got != want {
				return fmt.Errorf("harness/%s: %s has SHA-256 %s, want %s", v, name, got, want)
			}
			dir := filepath.Join(l.dir, v)
			tmp := dir + ".tmp"
			os.RemoveAll(tmp)
			if err := os.MkdirAll(tmp, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(tmp, "harness"), data, 0o755); err != nil {
				return err
			}
			return os.Rename(tmp, dir)
		}
		return fmt.Errorf("harness/%s has no %s", v, name)
	}
	return fmt.Errorf("no release harness/%s", v)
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
		if err != nil {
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
