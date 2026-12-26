// Package ci is harness ci: what CI runs, from the repo's root, on a host
// with Docker, in the environment image. It keeps the CI platform's own config to a few steps,
// so moving to another platform means little more than rewriting them.
package ci

import (
	"bytes"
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
	"time"

	"gopkg.in/yaml.v3"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

const usage = `usage: harness ci projects [--base <ref>]
       harness ci test --image <image> --cache <folder> <project>
       harness ci evidence --repo <owner/name> <project>
       harness ci releases --repo <owner/name>
       harness ci release --image <image> --cache <folder> --repo <owner/name>

Run from the repo's root; test and release on a host with Docker.
  projects  prints, as a JSON list, the projects to test: with --base,
            those a change since the base touches, when it touches only
            projects; otherwise every project.
  test      runs the project's test.ci command, from project.yaml, in the
            environment image. Each of the image's VOLUMEs is a folder in
            the cache folder, which CI keeps between runs.
  releases  prints the published release catalog as JSON.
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
	if fs.Parse(args[min(1, len(args)):]) != nil || ((verb == "test" || verb == "release") && (*image == "" || *cache == "")) {
		verb = ""
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness ci:", err)
		return 1
	}
	switch {
	case verb == "projects" && fs.NArg() == 0:
		var pick []string
		if pick, err = Projects(root, *base); err == nil {
			data, _ := json.Marshal(pick)
			fmt.Println(string(data))
		}
	case verb == "test" && fs.NArg() == 1:
		err = Test(ctx, root, *image, *cache, fs.Arg(0), os.Stdout)
	case verb == "baseline" && fs.NArg() == 1 && *repo != "" && *base != "" && *image != "" && *cache != "":
		err = baseline(ctx, root, *repo, *base, *image, *cache, fs.Arg(0), os.Stdout)
	case verb == "evidence" && fs.NArg() == 1 && *repo != "":
		err = publishEvidence(ctx, root, *repo, fs.Arg(0))
	case verb == "releases" && fs.NArg() == 0 && *repo != "":
		var catalog []publishedRelease
		if catalog, err = fetchReleases(ctx, *repo, os.Getenv("GITHUB_TOKEN")); err == nil {
			err = json.NewEncoder(os.Stdout).Encode(catalog)
		}
	case verb == "release" && fs.NArg() == 0 && *repo != "" && os.Getenv("GITHUB_TOKEN") != "":
		err = Release(ctx, root, *image, *cache, GitHub{Repo: *repo, Token: os.Getenv("GITHUB_TOKEN")}, os.Stdout)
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

// Test runs the project's test.ci command, in the checkout at root, in the
// image. What it prints goes to out.
const frameworkTarget = "./framework"

func Test(ctx context.Context, root, image, cache, name string, out io.Writer) error {
	if name == frameworkTarget {
		dir := filepath.Join(root, "framework")
		data, err := os.ReadFile(filepath.Join(dir, "framework.yaml"))
		if err != nil {
			return err
		}
		var framework struct {
			Command []string `yaml:"command"`
		}
		if err := yaml.Unmarshal(data, &framework); err != nil {
			return err
		}
		if len(framework.Command) == 0 {
			return fmt.Errorf("framework/framework.yaml needs a command")
		}
		args := append(framework.Command, "test")
		for i, arg := range args {
			args[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
		return runInImage(ctx, root, image, cache, dir, strings.Join(args, " "), nil, out)
	}
	p, err := project(root, name)
	if err != nil {
		return err
	}
	if p.Test == nil {
		fmt.Fprintf(out, "%s has no test command\n", name)
		return nil
	}
	if err := os.RemoveAll(filepath.Join(root, "projects", name, ".desktop", "ci-evidence")); err != nil {
		return err
	}
	return inImage(ctx, root, image, cache, name, p.Test.CI, []string{"HARNESS_EVIDENCE=" + filepath.Join(root, "projects", name, ".desktop", "ci-evidence")}, out)
}

// inImage runs a project.yaml command in the project's folder, in the
// image. The container shares the host's network, /tmp and Docker, and
// sees the checkout at the same path, so a project's tests can start
// containers of their own, as the harness's story does.
func inImage(ctx context.Context, root, image, cache, name, command string, env []string, out io.Writer) error {
	return runInImage(ctx, root, image, cache, filepath.Join(root, "projects", name), command, env, out)
}

func runInImage(ctx context.Context, root, image, cache, dir, command string, env []string, out io.Writer) error {
	var err error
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
	// It runs as this user, who owns the checkout, and may use Docker. It
	// has a name, so that when ctx ends it is removed: ending the docker
	// command alone leaves the container running.
	cname := fmt.Sprintf("harness-ci-%d-%d", os.Getpid(), time.Now().UnixNano())
	args := []string{"run", "--rm", "--name", cname, "--network", "host", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-v", root + ":" + root, "-v", "/tmp:/tmp", "-v", sock + ":" + sock,
		"-w", dir}
	if gid, ok := groupOf(sock); ok {
		args = append(args, "--group-add", fmt.Sprint(gid))
	}
	for _, v := range img.Volumes {
		host := filepath.Join(cache, strings.Trim(strings.ReplaceAll(v, "/", "-"), "-"))
		if err := os.MkdirAll(host, 0o755); err != nil {
			return err
		}
		args = append(args, "-v", host+":"+v)
	}
	// Git trusts the checkout, which Docker on a Mac shows as owned by
	// someone else; a Go build reads its status to stamp the binary.
	env = append([]string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=" + root}, env...)
	for _, e := range env {
		args = append(args, "-e", e)
	}
	args = append(args, image, "sh", "-c", command)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			exec.Command("docker", "rm", "-f", cname).Run()
		}
		return fmt.Errorf("%s: %s: %w", dir, command, err)
	}
	return nil
}

func project(root, name string) (*config.Project, error) {
	raw, err := os.ReadFile(filepath.Join(root, "projects", name, "project.yaml"))
	if err != nil {
		return nil, fmt.Errorf("no project %s here: %w", name, err)
	}
	return config.ParseProject(name, raw)
}

// Projects is the projects to test, in the checkout at root: those a
// change since base touches, when every file it changes is in a project,
// and otherwise every project.
func Projects(root, base string) ([]string, error) {
	paths, _ := filepath.Glob(filepath.Join(root, "projects", "*", "project.yaml"))
	all := []string{}
	for _, p := range paths {
		all = append(all, filepath.Base(filepath.Dir(p)))
	}
	framework := false
	if _, err := os.Stat(filepath.Join(root, "framework", "framework.yaml")); err == nil {
		framework = true
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if base == "" {
		return testTargets(all, framework), nil
	}
	out, err := git(root, "diff", "--name-only", base+"...HEAD")
	if err != nil {
		return nil, fmt.Errorf("git diff %s...HEAD: %w", base, err)
	}
	files := strings.Fields(out)
	return changed(files, testTargets(all, framework)), nil
}

func testTargets(projects []string, framework bool) []string {
	if framework {
		return append(projects, frameworkTarget)
	}
	return projects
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

// BuildImage builds the environment image from a Dockerfile, with no
// context, as image, unless it is there already: what CI on GitHub does in
// its own steps, and the built-in CI with this. The classic builder uses a
// base image already on this machine as it is; BuildKit asks the registry
// first, so it could not build offline.
func BuildImage(ctx context.Context, image string, dockerfile []byte, out io.Writer) error {
	if exec.CommandContext(ctx, "docker", "image", "inspect", image).Run() == nil {
		return nil
	}
	fmt.Fprintf(out, "building %s\n", image)
	cmd := exec.CommandContext(ctx, "docker", "build", "-q", "-t", image, "-")
	cmd.Env = append(os.Environ(), "DOCKER_BUILDKIT=0")
	cmd.Stdin = bytes.NewReader(dockerfile)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building %s: %w", image, err)
	}
	return nil
}
