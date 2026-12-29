package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type SSH struct {
	Host, User, Key string
	Port            int
}

var hostName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)
var login = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]*$`)

func (h SSH) args() ([]string, error) {
	if !hostName.MatchString(h.Host) || !login.MatchString(h.User) || h.Port < 1 || h.Port > 65535 {
		return nil, errors.New("invalid SSH host, user or port")
	}
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", "-o", "ForwardAgent=no", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=2", "-p", strconv.Itoa(h.Port), "-l", h.User}
	if h.Key != "" {
		args = append(args, "-i", h.Key)
	}
	return args, nil
}

func (h SSH) run(ctx context.Context, cmd string, input io.Reader) ([]byte, error) {
	args, err := h.args()
	if err != nil {
		return nil, err
	}
	c := exec.CommandContext(ctx, "ssh", append(args, h.Host, cmd)...)
	c.Stdin = input
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("SSH: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	return out, nil
}

func (h SSH) Platform(ctx context.Context, docker bool) (string, error) {
	command := `set -e
test "$(uname -s)" = Linux || { echo "Linux required" >&2; exit 1; }
systemctl --user show-environment >/dev/null
test "$(loginctl show-user "$(id -u)" -p Linger --value)" = yes || { echo "Enable lingering for this user" >&2; exit 1; }
test "$(df -Pk "$HOME" | awk 'END {print $4}')" -ge 1048576 || { echo "At least 1 GB of free disk space required" >&2; exit 1; }
`
	if docker {
		command += "docker info >/dev/null\ncommand -v git >/dev/null\n"
	}
	out, err := h.run(ctx, command+"uname -m", nil)
	if err != nil {
		return "", err
	}
	switch strings.TrimSpace(string(out)) {
	case "x86_64":
		return "linux-amd64", nil
	case "aarch64":
		return "linux-arm64", nil
	}
	return "", errors.New("unsupported CPU architecture")
}

// Installed distinguishes an existing service from a failed SSH connection.
func (h SSH) Installed(ctx context.Context, host Host) (bool, error) {
	if !host.Valid() {
		return false, errors.New("Invalid installation")
	}
	out, err := h.run(ctx, "if test -d ~/."+host.Installation()+"/managed; then echo yes; else echo no; fi", nil)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "yes", nil
}

func (h SSH) Tunnel(ctx context.Context, host Host) (string, string, context.CancelFunc, error) {
	args, err := h.args()
	if err != nil {
		return "", "", nil, err
	}
	if !host.Valid() {
		return "", "", nil, errors.New("Invalid installation")
	}
	token, err := h.run(ctx, "cat ~/."+host.Installation()+"/managed/token", nil)
	if err != nil {
		return "", "", nil, err
	}
	if len(token) != 64 {
		return "", "", nil, errors.New("invalid installation token")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", nil, err
	}
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(ctx)
	c := exec.CommandContext(ctx, "ssh", append(args, "-N", "-o", "ExitOnForwardFailure=yes", "-L", fmt.Sprintf("%s:127.0.0.1:%d", addr, host.Port), h.Host)...)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	if err := c.Start(); err != nil {
		cancel()
		return "", "", nil, err
	}
	done := make(chan error, 1)
	go func() {
		err := c.Wait()
		done <- fmt.Errorf("SSH tunnel closed: %s (%v)", strings.TrimSpace(stderr.String()), err)
		cancel()
	}()
	if err := waitForListener(ctx, addr, done); err != nil {
		cancel()
		return "", "", nil, err
	}
	return "http://" + addr, string(token), cancel, nil
}

// Starting ssh only confirms that the process launched. Wait for its
// forwarding socket before allowing callers to send the first request.
func waitForListener(ctx context.Context, addr string, done <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		if err == nil {
			conn.Close()
			return nil
		}
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			select {
			case err := <-done:
				return err
			default:
				return fmt.Errorf("Waiting for SSH forwarding: %w", ctx.Err())
			}
		case <-tick.C:
		}
	}
}

func (h Host) Installation() string {
	if h.Instance == "" {
		return h.Project
	}
	return h.Project + "-" + h.Instance
}
func (h Host) Valid() bool {
	return login.MatchString(h.Project) && (h.Instance == "" || login.MatchString(h.Instance)) && h.Port > 0 && h.Port <= 65535
}

func (h SSH) InstallLauncher(ctx context.Context, host Host, url string, checksum []byte) error {
	if !host.Valid() {
		return errors.New("Invalid installation")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	asset, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	if asset.StatusCode != 200 {
		asset.Body.Close()
		return fmt.Errorf("Launcher download: %s", asset.Status)
	}
	defer asset.Body.Close()
	cmd := fmt.Sprintf(`set -eu
umask 077
mkdir -p ~/.%[1]s
cd ~/.%[1]s
test ! -e managed || { echo "Already installed" >&2; exit 1; }
file=$(mktemp ./launcher.XXXXXX)
trap 'rm -f "$file"' EXIT
cat > "$file"
echo "%[2]x  $file" | sha256sum -c - >/dev/null
chmod 700 "$file"
mv "$file" launcher`, host.Installation(), checksum)
	_, err = h.run(ctx, cmd, asset.Body)
	return err
}

func (h SSH) Manage(ctx context.Context, req Request) (Status, error) {
	var status Status
	if !req.Host.Valid() {
		return status, errors.New("Invalid installation")
	}
	data, err := json.Marshal(req)
	if err != nil {
		return status, err
	}
	path := "~/." + req.Installation() + "/managed/launcher"
	if req.Op == "install" {
		path = "~/." + req.Installation() + "/launcher"
	}
	command := path + " manage " + req.Project
	if req.Instance != "" {
		command += " " + req.Instance
	}
	out, err := h.run(ctx, command, bytes.NewReader(data))
	if err != nil {
		return status, err
	}
	return status, json.Unmarshal(out, &status)
}
