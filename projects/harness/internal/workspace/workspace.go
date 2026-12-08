// Package workspace runs a session's container on the host's container
// runtime: docker or podman, which take the same flags for what is used here.
package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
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
	// Ports are published on the host's loopback, each at the same port.
	Ports []int
}

type Runtime struct {
	Bin string // docker or podman
}

// Tag is the session image's tag: the first 12 hex digits of the
// Dockerfile's SHA-256. CI tags the image it pushes the same way, so a
// Dockerfile that has not changed is never built again.
func Tag(dockerfile []byte) string {
	sum := sha256.Sum256(dockerfile)
	return hex.EncodeToString(sum[:])[:12]
}

// Pull gets the image from its registry, unless the host has it already.
// Images are tagged by their contents, so a tag never changes.
func (r Runtime) Pull(ctx context.Context, image string) error {
	if exec.CommandContext(ctx, r.Bin, "image", "inspect", image).Run() == nil {
		return nil
	}
	// The image is public. It is pulled without the host's own registry
	// logins, which a stale token would make the registry refuse.
	empty, err := os.MkdirTemp("", "harness-pull-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(empty)
	cmd := exec.CommandContext(ctx, r.Bin, "pull", "-q", image)
	cmd.Env = append(os.Environ(), "DOCKER_CONFIG="+empty, "REGISTRY_AUTH_FILE="+filepath.Join(empty, "auth.json"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("pulling %s: %v: %s", image, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Image is what a container needs to know about its image: the folders
// its Dockerfile names as VOLUMEs, which are its caches, and its PATH.
type Image struct {
	Volumes []string
	Path    string
}

func (r Runtime) Inspect(ctx context.Context, image string) (Image, error) {
	out, err := exec.CommandContext(ctx, r.Bin, "image", "inspect", "--format", "{{json .Config}}", image).Output()
	if err != nil {
		return Image{}, fmt.Errorf("inspecting %s: %v", image, err)
	}
	var c struct {
		Env     []string
		Volumes map[string]struct{}
	}
	if err := json.Unmarshal(out, &c); err != nil {
		return Image{}, err
	}
	img := Image{Path: "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	for v := range c.Volumes {
		img.Volumes = append(img.Volumes, v)
	}
	sort.Strings(img.Volumes)
	for _, e := range c.Env {
		if p, ok := strings.CutPrefix(e, "PATH="); ok {
			img.Path = p
		}
	}
	return img, nil
}

// Run runs the container to completion and removes it. Every container
// runs as the host user, so files it writes in the clone are the harness's.
func (r Runtime) Run(ctx context.Context, s Spec, out io.Writer) error {
	// host.docker.internal is the host, where the harness listens: Docker
	// Desktop names it, and on Linux this does.
	args := []string{"run", "--rm", "--name", s.Name, "--label", s.Label, "--add-host", "host.docker.internal:host-gateway"}
	if runtime.GOOS != "windows" {
		args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
	}
	for _, p := range s.Ports {
		args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:%d", p, p))
	}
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
