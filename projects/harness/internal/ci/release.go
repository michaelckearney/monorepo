package ci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// release releases each project that changed since its last release: a
// change under projects/<name>/ or under framework/, which every project
// builds on. The titles of the PRs that changed it, which are its squash
// commits' subjects, choose the version: fix: and the rest a patch, feat:
// a minor, and feat!: or any type with ! a major. It is tagged
// <name>/v<x.y.z>, with what the project's build command made, built in
// the image. The harness's major version is repo.yaml's version, so a !
// there is a minor. It runs on main after the tests pass.
func release(ctx context.Context, image, cache, repo, token string) error {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	paths, _ := filepath.Glob(filepath.Join("projects", "*", "project.yaml"))
	var failed []string
	for _, path := range paths {
		name := filepath.Base(filepath.Dir(path))
		if err := releaseProject(ctx, image, cache, repo, token, head, name); err != nil {
			fmt.Fprintf(os.Stderr, "harness ci: releasing %s: %v\n", name, err)
			failed = append(failed, name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("releasing %s failed", strings.Join(failed, ", "))
	}
	return nil
}

func releaseProject(ctx context.Context, image, cache, repo, token, head, name string) error {
	p, err := project(name)
	if err != nil {
		return err
	}
	if p.Build == nil {
		return nil
	}
	last := lastTag(name)
	if last != "" {
		if _, err := git("diff", "--quiet", last, head, "--", "projects/"+name, "framework"); err == nil {
			fmt.Printf("%s: no change since %s\n", name, last)
			return nil
		}
	}
	repoMajor := -1
	if name == "harness" {
		if repoMajor, err = repoVersion(); err != nil {
			return err
		}
	}
	version := next(last, name, repoMajor, bump(subjects(last, head, name)))
	tag := name + "/" + version
	fmt.Printf("%s: releasing %s\n", name, tag)

	root, _ := os.Getwd()
	result := filepath.Join(root, ".release-"+name+".json")
	defer os.Remove(result)
	// GITHUB_REPOSITORY is where a desktop app built here looks for its
	// next version.
	env := []string{"HARNESS_VERSION=" + version, "HARNESS_RESULT=" + result, "GITHUB_REPOSITORY=" + repo}
	if err := inImage(ctx, image, cache, name, p.Build.Command, env); err != nil {
		return err
	}
	assets := map[string]string{} // released name: path
	for _, a := range p.Build.Artifacts {
		assets[a.Target] = filepath.Join("projects", name, a.Source)
	}
	if data, err := os.ReadFile(result); err == nil {
		var r struct {
			Artifacts []string `json:"artifacts"`
		}
		json.Unmarshal(data, &r)
		for _, a := range r.Artifacts {
			assets[filepath.Base(a)] = filepath.Join("projects", name, a)
		}
	}
	if len(assets) == 0 {
		return fmt.Errorf("the build made no artifacts")
	}
	sums := filepath.Join(root, ".release-"+name+"-SHA256SUMS")
	defer os.Remove(sums)
	if err := writeSums(sums, assets); err != nil {
		return err
	}
	assets["SHA256SUMS"] = sums
	notes := changes(last, head, name)
	return publish(ctx, repo, token, tag, head, notes, assets)
}

// writeSums writes the shasum -a 256 listing of the release's assets, by
// the names they are released as, to path.
func writeSums(path string, assets map[string]string) error {
	names := make([]string, 0, len(assets))
	for n := range assets {
		names = append(names, n)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, n := range names {
		f, err := os.Open(assets[n])
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%x  %s\n", h.Sum(nil), n)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// lastTag is the project's newest release tag, or "".
func lastTag(name string) string {
	out, _ := git("tag", "--list", name+"/v*")
	best := ""
	for _, t := range strings.Fields(out) {
		if semver(strings.TrimPrefix(t, name+"/")) != nil && (best == "" || slices.Compare(semver(strings.TrimPrefix(t, name+"/")), semver(strings.TrimPrefix(best, name+"/"))) > 0) {
			best = t
		}
	}
	return best
}

// Bumps, from the smallest.
const (
	patch = iota
	minor
	major
)

var titleRe = regexp.MustCompile(`^(\w+)(\([^)]*\))?(!)?:`)

// bump is the largest change the titles say: any with ! is a major, feat
// a minor, and anything else a patch.
func bump(titles []string) int {
	b := patch
	for _, t := range titles {
		m := titleRe.FindStringSubmatch(t)
		switch {
		case m == nil:
		case m[3] == "!":
			b = max(b, major)
		case m[1] == "feat":
			b = max(b, minor)
		}
	}
	return b
}

// next is the version after last, by the bump. repoMajor, when not -1, is
// the major the release must have: a new one starts at .0.0, and a major
// bump within it is a minor.
func next(last, name string, repoMajor, b int) string {
	v := semver(strings.TrimPrefix(last, name+"/"))
	switch {
	case v == nil && repoMajor < 0:
		return "v0.1.0"
	case v == nil || (repoMajor >= 0 && v[0] != repoMajor):
		return fmt.Sprintf("v%d.0.0", max(repoMajor, 0))
	case b == major && repoMajor < 0:
		return fmt.Sprintf("v%d.0.0", v[0]+1)
	case b == patch:
		return fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2]+1)
	}
	return fmt.Sprintf("v%d.%d.0", v[0], v[1]+1)
}

func semver(v string) []int {
	m := regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`).FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	out := make([]int, 3)
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out
}

func repoVersion() (int, error) {
	data, err := os.ReadFile("repo.yaml")
	if err != nil {
		return 0, err
	}
	m := regexp.MustCompile(`(?m)^version:\s*(\d+)\s*$`).FindSubmatch(data)
	if m == nil {
		return 0, fmt.Errorf("repo.yaml names no version")
	}
	return strconv.Atoi(string(m[1]))
}

// subjects are the subjects of the commits the release adds, newest first.
func subjects(last, head, name string) []string {
	rng := head
	if last != "" {
		rng = last + ".." + head
	}
	out, _ := git("log", "--format=%s", rng, "--", "projects/"+name, "framework")
	return strings.Split(strings.TrimSpace(out), "\n")
}

// changes is the release's notes: the subjects of the commits it adds.
func changes(last, head, name string) string {
	rng := head
	if last != "" {
		rng = last + ".." + head
	}
	out, _ := git("log", "--format=- %s", rng, "--", "projects/"+name, "framework")
	return strings.TrimSpace(out)
}

func git(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output()
	return strings.TrimSpace(string(out)), err
}

// publish makes the GitHub release, which tags head, and uploads its
// assets.
func publish(ctx context.Context, repo, token, tag, head, notes string, assets map[string]string) error {
	body, _ := json.Marshal(map[string]any{"tag_name": tag, "target_commitish": head, "name": tag, "body": notes, "make_latest": "false"})
	var rel struct {
		ID int64 `json:"id"`
	}
	if err := gh(ctx, token, "POST", "https://api.github.com/repos/"+repo+"/releases", "application/json", bytes.NewReader(body), &rel); err != nil {
		return err
	}
	names := make([]string, 0, len(assets))
	for n := range assets {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		f, err := os.Open(assets[n])
		if err != nil {
			return err
		}
		u := fmt.Sprintf("https://uploads.github.com/repos/%s/releases/%d/assets?name=%s", repo, rel.ID, url.QueryEscape(n))
		err = gh(ctx, token, "POST", u, "application/octet-stream", f, nil)
		f.Close()
		if err != nil {
			return fmt.Errorf("uploading %s: %w", n, err)
		}
		fmt.Printf("  %s\n", n)
	}
	return nil
}

func gh(ctx context.Context, token, method, u, ctype string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if f, ok := body.(*os.File); ok {
		if st, err := f.Stat(); err == nil {
			req.ContentLength = st.Size()
		}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", ctype)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s: %s", method, u, resp.Status, data)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}
