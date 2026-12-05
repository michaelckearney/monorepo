// Package ci is harness ci: what CI runs, from the repo's root, on a host
// with Docker, in the environment image. It keeps the CI platform's own config to a few steps,
// so moving to another platform means little more than rewriting them.
package ci

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

const usage = `usage: harness ci projects [--base <ref>]
       harness ci test --image <image> --cache <folder> <project>
       harness ci release --image <image> --cache <folder> --repo <owner/name>

Run from the repo's root; test and release on a host with Docker.
  projects  prints, as a JSON list, the projects to test: with --base,
            those a change since the base touches, when it touches only
            projects; otherwise every project.
  test      runs the project's test command, from project.yaml, in the
            environment image. Each of the image's VOLUMEs is a folder in
            the cache folder, which CI keeps between runs.
  release   releases each project that changed since its last release,
            versioned by the titles of the PRs that changed it, with what
            its build command makes. It needs the repo's tags, and
            GITHUB_TOKEN.
`

// Run runs harness ci with its arguments, and returns the exit code.
func Run(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("harness ci", flag.ContinueOnError)
	image := fs.String("image", "", "the environment image")
	cache := fs.String("cache", "", "the folder the image's caches are kept in")
	repo := fs.String("repo", "", "the repo, owner/name")
	base := fs.String("base", "", "the ref a change is against")
	fs.SetOutput(io.Discard)
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	if fs.Parse(args[min(1, len(args)):]) != nil || (verb != "projects" && (*image == "" || *cache == "")) {
		verb = ""
	}
	var err error
	switch {
	case verb == "projects" && fs.NArg() == 0:
		err = projects(*base)
	case verb == "test" && fs.NArg() == 1:
		err = test(ctx, *image, *cache, fs.Arg(0))
	case verb == "release" && fs.NArg() == 0 && *repo != "" && os.Getenv("GITHUB_TOKEN") != "":
		err = release(ctx, *image, *cache, *repo, os.Getenv("GITHUB_TOKEN"))
	default:
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness ci:", err)
		return 1
	}
	return 0
}

// sock is the Docker daemon's socket.
const sock = "/var/run/docker.sock"

// test runs the project's test command in the image.
func test(ctx context.Context, image, cache, name string) error {
	p, err := project(name)
	if err != nil {
		return err
	}
	if p.Test == nil {
		fmt.Printf("%s has no test command\n", name)
		return nil
	}
	return inImage(ctx, image, cache, name, p.Test.Command, nil)
}

// inImage runs a project.yaml command in the project's folder, in the
// image. The container shares the host's network, /tmp and Docker, and
// sees the checkout at the same path, so a project's tests can start
// containers of their own, as the harness's story does.
func inImage(ctx context.Context, image, cache, name, command string, env []string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if cache, err = filepath.Abs(cache); err != nil {
		return err
	}
	rt := workspace.Runtime{Bin: "docker"}
	if err := rt.Pull(ctx, image); err != nil {
		return err
	}
	img, err := rt.Inspect(ctx, image)
	if err != nil {
		return err
	}
	// It runs as this user, who owns the checkout, and may use Docker.
	args := []string{"run", "--rm", "--network", "host", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-v", root + ":" + root, "-v", "/tmp:/tmp", "-v", sock + ":" + sock,
		"-w", filepath.Join(root, "projects", name)}
	if st, err := os.Stat(sock); err == nil {
		args = append(args, "--group-add", fmt.Sprint(st.Sys().(*syscall.Stat_t).Gid))
	}
	for _, v := range img.Volumes {
		host := filepath.Join(cache, strings.Trim(strings.ReplaceAll(v, "/", "-"), "-"))
		if err := os.MkdirAll(host, 0o755); err != nil {
			return err
		}
		args = append(args, "-v", host+":"+v)
	}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	args = append(args, image, "sh", "-c", command)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %s: %w", name, command, err)
	}
	return nil
}

func project(name string) (*config.Project, error) {
	raw, err := os.ReadFile(filepath.Join("projects", name, "project.yaml"))
	if err != nil {
		return nil, fmt.Errorf("no project %s here: %w", name, err)
	}
	return config.ParseProject(name, raw)
}

// projects prints the projects to test, as a JSON list: those a change
// since base touches, when every file it changes is in a project, and
// otherwise every project.
func projects(base string) error {
	paths, _ := filepath.Glob(filepath.Join("projects", "*", "project.yaml"))
	var all []string
	for _, p := range paths {
		all = append(all, filepath.Base(filepath.Dir(p)))
	}
	pick := all
	if base != "" {
		out, err := git("diff", "--name-only", base+"...HEAD")
		if err != nil {
			return fmt.Errorf("git diff %s...HEAD: %w", base, err)
		}
		pick = changed(strings.Fields(out), all)
	}
	data, _ := json.Marshal(pick)
	fmt.Println(string(data))
	return nil
}

// changed is the projects files are in, or every project when a file is
// in none, or there are no files.
func changed(files, all []string) []string {
	var out []string
	for _, f := range files {
		p, ok := strings.CutPrefix(f, "projects/")
		name, _, _ := strings.Cut(p, "/")
		if !ok || !slices.Contains(all, name) {
			return all
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}
