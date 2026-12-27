package shell

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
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

func (h SSH) platform(ctx context.Context) (string, error) {
	command := `set -e
test "$(uname -s)" = Linux || { echo "Linux required" >&2; exit 1; }
systemctl --user show-environment >/dev/null
test "$(loginctl show-user "$(id -u)" -p Linger --value)" = yes || { echo "Enable lingering for this user" >&2; exit 1; }
test "$(df -Pk "$HOME" | awk 'END {print $4}')" -ge 1048576 || { echo "At least 1 GB of free disk space required" >&2; exit 1; }
`
	if managed.Application.Docker {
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

func (h SSH) tunnel(ctx context.Context, port int) (string, string, context.CancelFunc, error) {
	args, err := h.args()
	if err != nil {
		return "", "", nil, err
	}
	token, err := h.run(ctx, "cat ~/."+appstate.Project+"/managed/token", nil)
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
	c := exec.CommandContext(ctx, "ssh", append(args, "-N", "-o", "ExitOnForwardFailure=yes", "-L", fmt.Sprintf("%s:127.0.0.1:%d", addr, port), h.Host)...)
	if err := c.Start(); err != nil {
		cancel()
		return "", "", nil, err
	}
	go func() { c.Wait(); cancel() }()
	return "http://" + addr, string(token), cancel, nil
}

type manageArgs struct {
	Op, ID, Name      string
	SSH               SSH
	Major             int
	Settings, Secrets map[string]string
	Clear             []string
	KeepData          bool
	Handoff           string
}

type setup struct {
	Fields []managed.Field
	Majors []int
	Status managed.Status
}

type available struct {
	version, launcher, sums string
}

func releasesFor(ctx context.Context, platform string) ([]int, map[int]available, error) {
	r := releases{repo: appstate.Releases, project: appstate.Project, client: &http.Client{Timeout: 2 * time.Minute}}
	if r.repo == "" || r.project == "" {
		return nil, nil, errors.New("a release build is required")
	}
	resp, err := r.get(ctx, "https://api.github.com/repos/"+r.repo+"/releases?per_page=100")
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	var rels []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rels); err != nil {
		return nil, nil, err
	}
	latest := map[int]available{}
	var majors []int
	name := r.project + "-launcher-" + platform

	for _, rel := range rels {
		v, ok := strings.CutPrefix(rel.Tag, r.project+"/v")
		if !ok || rel.Draft || rel.Prerelease || parts(v) == nil {
			continue
		}
		major := parts(v)[0]
		if old := latest[major].version; old != "" && !newer(v, old) {
			continue
		}
		var file, sha, runtime string
		for _, a := range rel.Assets {
			if a.Name == name {
				file = a.URL
			}
			if a.Name == r.project+"-runtime-"+platform {
				runtime = a.URL
			}
			if a.Name == "SHA256SUMS" {
				sha = a.URL
			}
		}
		if file != "" && sha != "" && runtime != "" {
			if latest[major].version == "" {
				majors = append(majors, major)
			}
			latest[major] = available{v, file, sha}
		}
	}
	slices.Sort(majors)
	slices.Reverse(majors)
	if len(majors) == 0 {
		return nil, nil, errors.New("no server releases for " + platform)
	}
	return majors, latest, nil
}

func (h SSH) installLauncher(ctx context.Context, platform string, major int) error {
	_, versions, err := releasesFor(ctx, platform)
	if err != nil {
		return err
	}
	selected, ok := versions[major]
	if !ok {
		return errors.New("no launcher for selected version")
	}
	r := releases{repo: appstate.Releases, project: appstate.Project, client: &http.Client{Timeout: 2 * time.Minute}}
	checksum, err := r.sum(ctx, selected.sums, r.project+"-launcher-"+platform)
	if err != nil {
		return err
	}
	asset, err := r.get(ctx, selected.launcher)
	if err != nil {
		return err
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
mv "$file" launcher`, r.project, checksum)
	_, err = h.run(ctx, cmd, asset.Body)
	return err
}

func (h SSH) manage(ctx context.Context, req managed.Request) (managed.Status, error) {
	var status managed.Status
	data, err := json.Marshal(req)
	if err != nil {
		return status, err
	}
	path := "~/." + req.Project + "/managed/launcher"
	if req.Op == "install" {
		path = "~/." + req.Project + "/launcher"
	}
	command := path + " manage " + req.Project
	out, err := h.run(ctx, command, bytes.NewReader(data))
	if err != nil {
		return status, err
	}
	return status, json.Unmarshal(out, &status)
}

// Manage runs the same provisioning path without opening a window, for
// scripted deployments. Read secrets only from stdin.
func Manage() error {
	s := &shell{servers: loadServers(desktop.DataDir())}
	var args manageArgs
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 4<<20)).Decode(&args); err != nil {
		return err
	}
	if args.Op == "uninstall" {
		return errors.New("uninstall from Connections")
	}
	result, err := s.manageServer(args)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func (s *shell) manage(raw json.RawMessage) (any, error) {
	var a manageArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	return s.manageServer(a)
}

func (s *shell) manageServer(a manageArgs) (setup, error) {
	s.management.Lock()
	defer s.management.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	result := setup{Fields: managed.Application.Fields}
	if !login.MatchString(appstate.Project) {
		return result, errors.New("invalid project")
	}
	var sv Server
	if a.ID != "" {
		var ok bool
		sv, ok = s.servers.get(a.ID)
		if !ok || sv.SSH == nil {
			return result, errors.New("no managed server")
		}
		a.SSH = *sv.SSH
	}
	req := managed.Request{Op: a.Op, Host: managed.Host{Repo: appstate.Releases, Project: appstate.Project, Major: a.Major, Port: managed.Application.Port}, Settings: a.Settings, Secrets: a.Secrets, Clear: a.Clear, KeepData: a.KeepData}
	if req.Port == 0 {
		req.Port = 7400
	}
	if a.Op == "uninstall" {
		if sv.SSH == nil {
			return result, errors.New("select an installed server")
		}
		if !s.confirm("Uninstall "+sv.Name+"?", "This removes the server, service and credentials from "+a.SSH.Host+".", "Uninstall") {
			return result, errCancelled
		}
		if _, err := a.SSH.manage(ctx, req); err != nil {
			return result, err
		}
		_, err := s.removeServer(a.ID, false)
		return result, err
	}
	if a.Op == "refresh" {
		status, err := a.SSH.manage(ctx, managed.Request{Op: "status", Host: req.Host})
		result.Status = status
		return result, err
	}
	if a.Op == "status" || a.Op == "configure" {
		status, err := a.SSH.manage(ctx, managed.Request{Op: "status", Host: req.Host})
		if err != nil {
			return result, err
		}
		result.Status = status
	}
	if a.Op == "status" || a.Op == "inspect" {
		platform, err := a.SSH.platform(ctx)
		if err != nil {
			return result, err
		}
		result.Majors, _, err = releasesFor(ctx, platform)
		if err != nil && a.Op == "status" {
			// Editing an installed server must still work during a release store outage.
			result.Majors = []int{result.Status.Major}
			return result, nil
		}
		return result, err
	}
	if a.Op == "install" || a.Op == "configure" {
		fields := map[string]managed.Field{}
		for _, f := range result.Fields {
			fields[f.Key] = f
		}
		for k, v := range req.Settings {
			f, ok := fields[k]
			if !ok || f.Secret || len(f.Options) > 0 && !slices.Contains(f.Options, v) {
				return result, fmt.Errorf("invalid setting %s", k)
			}
		}
		for k := range req.Secrets {
			if !fields[k].Secret {
				return result, fmt.Errorf("invalid secret %s", k)
			}
		}
		for _, k := range req.Clear {
			if !fields[k].Secret {
				return result, fmt.Errorf("invalid secret %s", k)
			}
		}
		present := map[string]bool{}
		for _, key := range result.Status.Secrets {
			present[key] = true
		}
		for _, key := range a.Clear {
			delete(present, key)
		}
		for key := range a.Secrets {
			present[key] = true
		}
		if config := managed.Application.Config; config != nil {
			var err error
			req.Config, err = config(req.Settings, present)
			if err != nil {
				return result, err
			}
		}
	}
	if a.Op == "install" {
		if a.Handoff != "" {
			b, err := os.ReadFile(a.Handoff)
			if err != nil {
				return result, err
			}
			req.Handoff = string(b)
		}
		platform, err := a.SSH.platform(ctx)
		if err != nil {
			return result, err
		}
		if err := a.SSH.installLauncher(ctx, platform, a.Major); err != nil {
			return result, err
		}
	}
	status, err := a.SSH.manage(ctx, req)
	if err != nil {
		return result, err
	}
	result.Status = status
	if a.Op == "install" {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = a.SSH.Host
		}
		err = s.servers.add(Server{Name: name, URL: a.SSH.User + "@" + a.SSH.Host, SSH: &a.SSH, Port: req.Port})
	}
	return result, err
}
