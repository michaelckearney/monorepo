package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
)

type SSH = managed.SSH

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

func installLauncher(ctx context.Context, ssh SSH, host managed.Host, platform string) error {
	_, versions, err := releasesFor(ctx, platform)
	if err != nil {
		return err
	}
	selected, ok := versions[host.Major]
	if !ok {
		return errors.New("no launcher for selected version")
	}
	r := releases{repo: appstate.Releases, project: appstate.Project, client: &http.Client{Timeout: 2 * time.Minute}}
	checksum, err := r.sum(ctx, selected.sums, r.project+"-launcher-"+platform)
	if err != nil {
		return err
	}
	return ssh.InstallLauncher(ctx, host, selected.launcher, checksum)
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
	if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]*$`).MatchString(appstate.Project) {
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
		if _, err := a.SSH.Manage(ctx, req); err != nil {
			return result, err
		}
		_, err := s.removeServer(a.ID, false)
		return result, err
	}
	if a.Op == "refresh" {
		status, err := a.SSH.Manage(ctx, managed.Request{Op: "status", Host: req.Host})
		result.Status = status
		return result, err
	}
	if a.Op == "status" || a.Op == "configure" {
		status, err := a.SSH.Manage(ctx, managed.Request{Op: "status", Host: req.Host})
		if err != nil {
			return result, err
		}
		result.Status = status
	}
	if a.Op == "status" || a.Op == "inspect" {
		platform, err := a.SSH.Platform(ctx, managed.Application.Docker)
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
		platform, err := a.SSH.Platform(ctx, managed.Application.Docker)
		if err != nil {
			return result, err
		}
		if err := installLauncher(ctx, a.SSH, req.Host, platform); err != nil {
			return result, err
		}
	}
	status, err := a.SSH.Manage(ctx, req)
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
