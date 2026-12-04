// Package ci is harness ci: what CI runs, from the repo's root, on a host
// with Docker, in the environment image. It keeps the CI platform's own config to a few steps,
// so moving to another platform means little more than rewriting them.
package ci

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

const usage = `usage: harness ci test --image <image> --cache <folder> <project>

Run from the repo's root, on a host with Docker.
  test   runs the project's test command, from project.yaml, in the
         environment image. Each of the image's VOLUMEs is a folder in the
         cache folder, which CI keeps between runs.
`

// Run runs harness ci with its arguments, and returns the exit code.
func Run(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("harness ci", flag.ContinueOnError)
	image := fs.String("image", "", "the environment image")
	cache := fs.String("cache", "", "the folder the image's caches are kept in")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	if len(args) == 0 || args[0] != "test" || fs.Parse(args[1:]) != nil || fs.NArg() != 1 || *image == "" || *cache == "" {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if err := test(ctx, *image, *cache, fs.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "harness ci:", err)
		return 1
	}
	return 0
}

// sock is the Docker daemon's socket.
const sock = "/var/run/docker.sock"

// test runs the project's test command in the project's folder, in the
// image. The container shares the host's network, /tmp and Docker, and
// sees the checkout at the same path, so a project's tests can start
// containers of their own, as the harness's story does.
func test(ctx context.Context, image, cache, name string) error {
	p, err := project(name)
	if err != nil {
		return err
	}
	if p.Test == nil {
		fmt.Printf("%s has no test command\n", name)
		return nil
	}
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
	args = append(args, image, "sh", "-c", p.Test.Command)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s's tests: %w", name, err)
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
