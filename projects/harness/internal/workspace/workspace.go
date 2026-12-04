// Package workspace runs a session's container on the host's container
// runtime: docker or podman, which take the same flags for what is used here.
package workspace

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type Mount struct {
	Host, Container string
	ReadOnly        bool
}

type Spec struct {
	Name string
	// Label marks the container as this harness's, so the harness can
	// remove what a crash left behind.
	Label   string
	Image   string
	Mounts  []Mount
	Env     []string
	Workdir string
	Cmd     []string
}

type Runtime struct {
	Bin string // docker or podman
}

// EnsureImage builds the image from the build context tar unless the tag
// already exists, so an unchanged Dockerfile is built once.
func (r Runtime) EnsureImage(ctx context.Context, tag string, buildContext func() (io.Reader, error)) error {
	if exec.CommandContext(ctx, r.Bin, "image", "inspect", tag).Run() == nil {
		return nil
	}
	tar, err := buildContext()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, r.Bin, "build", "-q", "-t", tag, "-")
	// The classic builder uses a base image that is already on the host as
	// it is; BuildKit asks the registry about it first, even when no pull
	// is needed, so it cannot build offline.
	cmd.Env = append(os.Environ(), "DOCKER_BUILDKIT=0")
	cmd.Stdin = tar
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("building the session image: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Run runs the container to completion and removes it. Every container
// runs as the host user, so files it writes in the clone are the harness's.
func (r Runtime) Run(ctx context.Context, s Spec, out io.Writer) error {
	// host.docker.internal is the host, where the harness listens: Docker
	// Desktop names it, and on Linux this does.
	args := []string{"run", "--rm", "--name", s.Name, "--label", s.Label, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--add-host", "host.docker.internal:host-gateway"}
	for _, m := range s.Mounts {
		v := m.Host + ":" + m.Container
		if m.ReadOnly {
			v += ":ro"
		}
		args = append(args, "-v", v)
	}
	for _, e := range s.Env {
		args = append(args, "-e", e)
	}
	if s.Workdir != "" {
		args = append(args, "-w", s.Workdir)
	}
	args = append(args, s.Image)
	args = append(args, s.Cmd...)
	cmd := exec.CommandContext(ctx, r.Bin, args...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// Stop removes a container that is still running.
func (r Runtime) Stop(name string) {
	exec.Command(r.Bin, "rm", "-f", name).Run()
}

// Gateway is the address containers reach the host at, on Linux, where the
// harness must listen for them: the default bridge network's gateway.
// Docker Desktop forwards host.docker.internal to the host's loopback, so
// there it is "".
func (r Runtime) Gateway() (string, error) {
	if runtime.GOOS != "linux" {
		return "", nil
	}
	out, err := exec.Command(r.Bin, "network", "inspect", "bridge", "--format", "{{(index .IPAM.Config 0).Gateway}}").Output()
	if err != nil {
		return "", fmt.Errorf("finding the container network's gateway: %v", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// StopAll removes every container with the label, such as those a harness
// left running when it was killed.
func (r Runtime) StopAll(label string) {
	out, err := exec.Command(r.Bin, "ps", "-aq", "--filter", "label="+label).Output()
	if err != nil {
		return
	}
	if ids := strings.Fields(string(out)); len(ids) > 0 {
		exec.Command(r.Bin, append([]string{"rm", "-f"}, ids...)...).Run()
	}
}
