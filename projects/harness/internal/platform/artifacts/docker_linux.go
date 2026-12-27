package artifacts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
	"golang.org/x/sys/unix"
)

// Never give the repository's image mount privileges. The pinned Ubuntu
// base supplies the runtime's dynamic libraries and the unprivileged probe.
const helperImage = "ubuntu@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09"

type helper struct {
	rt               workspace.Runtime
	label, dir, name string
	conn             *net.UnixConn
	done             chan error
}

func tryMount(ctx context.Context, v *View, rt workspace.Runtime, label, client string) (*mount, error) {
	if rt.Bin != "docker" {
		return nil, nil
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := rt.Pull(ctx, helperImage); err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(v.dir))
	h := &helper{rt: rt, label: label, dir: v.dir, name: fmt.Sprintf("harness-files-%x", sum[:8])}
	fd, err := h.start(ctx, client)
	if err != nil {
		return nil, err
	}
	m := &mount{view: v, helper: h}
	if err := m.serve(fd); err != nil {
		h.close()
		return nil, err
	}
	if err := h.probe(ctx); err != nil {
		h.close()
		return nil, err
	}
	log.Printf("harness: verified lazy artifact mount for %s", filepath.Base(filepath.Dir(filepath.Dir(v.dir))))
	return m, nil
}

func (h *helper) args() []string {
	// Only this staging directory is shared. Docker's default AppArmor
	// profile disallows mount(2), even with SYS_ADMIN.
	return []string{"run", "--rm", "--label", h.label, "--read-only", "--network", "none",
		"--cap-drop", "ALL", "--cap-add", "SYS_ADMIN", "--security-opt", "no-new-privileges",
		"--security-opt", "apparmor=unconfined", "--mount",
		"type=bind,src=" + filepath.Dir(h.dir) + ",dst=/mnt,bind-propagation=rshared"}
}

func (h *helper) start(ctx context.Context, client string) (int, error) {
	// The outer session directory is 0700. Inside it, let container root
	// traverse the staging directory and connect without DAC_OVERRIDE.
	parent := filepath.Dir(h.dir)
	if err := os.Chmod(parent, 0711); err != nil {
		return -1, err
	}
	// Linux limits Unix socket addresses to 108 bytes, including the
	// terminator. The server's storage path can be much longer.
	stage, err := os.Open(parent)
	if err != nil {
		return -1, err
	}
	defer stage.Close()
	socket := fmt.Sprintf("/proc/self/fd/%d/control", stage.Fd())
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return -1, err
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0622); err != nil {
		return -1, err
	}
	args := append(h.args(), "--name", h.name, "--device", "/dev/fuse",
		"--mount", "type=bind,src="+client+",dst=/harness,readonly", "--entrypoint", "/harness", helperImage, "artifact-mount")
	cmd := exec.Command(h.rt.Bin, args...)
	var output bytes.Buffer
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return -1, err
	}
	h.done = make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if err != nil {
			err = fmt.Errorf("artifact helper: %w: %s", err, strings.TrimSpace(output.String()))
		}
		h.done <- err
		listener.Close()
	}()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	h.conn, err = listener.AcceptUnix()
	if err == nil {
		deadline, _ := ctx.Deadline()
		h.conn.SetReadDeadline(deadline)
		var fd int
		fd, err = receiveFD(h.conn)
		if err == nil {
			return fd, nil
		}
	}
	if exit := h.close(); exit != nil {
		return -1, exit
	}
	return -1, err
}

// Check the actual bind as the session user. A private mount namespace
// can otherwise give Docker an empty, perfectly readable directory.
func (h *helper) probe(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, h.rt.Bin, "run", "--rm", "--label", h.label,
		"--read-only", "--network", "none", "--cap-drop", "ALL",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-v", h.dir+":/files:ro", "--entrypoint", "/usr/bin/stat", helperImage, "-f", "-c", "%t", "/files")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("checking artifact bind: %w: %s", err, out)
	}
	if strings.TrimSpace(string(out)) != fmt.Sprintf("%x", unix.FUSE_SUPER_MAGIC) {
		return fmt.Errorf("Docker cannot see the FUSE mount")
	}
	return nil
}

func (h *helper) close() error {
	if h.conn != nil {
		h.conn.Close()
	}
	select {
	case err := <-h.done:
		if err == nil {
			return nil
		}
		log.Print(err)
	case <-time.After(5 * time.Second):
		h.rt.Stop(h.name)
	}
	return detach(context.Background(), h.rt, h.label, h.dir)
}

// A SIGKILL can leave a disconnected mount behind. Detach from a fresh
// helper before any directory removal or eager writes.
func detach(ctx context.Context, rt workspace.Runtime, label, dir string) error {
	var st unix.Statfs_t
	err := unix.Statfs(dir, &st)
	if os.IsNotExist(err) || err == nil && st.Type != unix.FUSE_SUPER_MAGIC {
		return nil
	}
	if err != nil && err != unix.ENOTCONN {
		return err
	}
	h := &helper{rt: rt, label: label, dir: dir}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	args := append(h.args(), "--entrypoint", "/usr/bin/umount", helperImage, "-l", "/mnt/files")
	if out, err := exec.CommandContext(ctx, rt.Bin, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("detaching %s: %w: %s", dir, err, out)
	}
	return nil
}
