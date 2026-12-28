package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/framework/internal/managed"
)

var namePattern = regexp.MustCompile("^[a-z][a-z0-9_-]*$")

func command(ctx context.Context, args []string) error {
	if len(args) < 2 || len(args) > 3 || !namePattern.MatchString(args[1]) || len(args) == 3 && !namePattern.MatchString(args[2]) {
		return errors.New("usage: launcher serve|manage <project>")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	target := managed.Host{Project: args[1]}
	if len(args) == 3 {
		target.Instance = args[2]
	}
	root := filepath.Join(home, "."+target.Installation(), "managed")
	l := &launcher{dir: filepath.Join(root, "runtimes")}
	if args[0] == "serve" {
		if err := managed.Load(filepath.Join(root, "host"), &l.host); err != nil {
			return err
		}
		if l.host.Project != target.Project || l.host.Instance != target.Instance {
			return errors.New("wrong installation")
		}
		if l.serve(ctx) != 0 {
			return errors.New("server stopped")
		}
		return nil
	}
	if args[0] != "manage" {
		return errors.New("unknown command")
	}
	var req managed.Request
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 4<<20)).Decode(&req); err != nil {
		return err
	}
	if req.Project != args[1] || req.Instance != target.Instance {
		return errors.New("wrong project")
	}
	result, err := l.manage(ctx, root, req)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func (l *launcher) manage(ctx context.Context, root string, r managed.Request) (result managed.Status, failure error) {
	var status managed.Status
	unit := "desktop-" + r.Installation() + ".service"
	home, err := os.UserHomeDir()
	if err != nil {
		return status, err
	}
	unitFile := filepath.Join(home, ".config", "systemd", "user", unit)
	hostFile := filepath.Join(root, "host")
	data := filepath.Join(root, "data")
	if r.Op == "install" {
		if r.Port < 1 || r.Port > 65535 || r.Major < 0 || r.Repo == "" {
			return status, errors.New("invalid server settings")
		}
		if _, err := os.Stat(unitFile); !os.IsNotExist(err) {
			return status, errors.New("service already installed")
		}
		if err := os.Mkdir(root, 0700); err != nil {
			return status, fmt.Errorf("creating installation: %w", err)
		}
		defer func() {
			if failure != nil {
				systemctl(context.Background(), "disable", "--now", unit)
				os.Remove(unitFile)
				systemctl(context.Background(), "daemon-reload")
				os.RemoveAll(root)
			}
		}()
		l.host = r.Host
		if err := os.Rename(filepath.Join(filepath.Dir(root), "launcher"), filepath.Join(root, "launcher")); err != nil {
			return status, err
		}
		if err := os.MkdirAll(l.dir, 0700); err != nil {
			return status, err
		}
		if err := os.MkdirAll(data, 0700); err != nil {
			return status, err
		}
		if r.Handoff != "" {
			if err := managed.Write(filepath.Join(data, "handoff.json"), []byte(r.Handoff)); err != nil {
				return status, err
			}
		}
		if err := managed.Write(filepath.Join(root, "token"), []byte(hex.EncodeToString(randBytes()))); err != nil {
			return status, err
		}
		if err := managed.Save(hostFile, l.host); err != nil {
			return status, err
		}
	} else {
		if err := managed.Load(hostFile, &l.host); err != nil {
			return status, err
		}
		if l.host.Project != r.Project || l.host.Instance != r.Instance {
			return status, errors.New("wrong installation")
		}
	}
	status.Host = l.host
	if r.Op == "status" {
		if err := managed.Load(filepath.Join(root, "settings"), &status.Settings); err != nil {
			return status, err
		}
		var runtime managed.Status
		if err := managed.Load(filepath.Join(l.dir, "status"), &runtime); err == nil {
			status.State, status.Version = runtime.State, runtime.Version
		}
		files, _ := os.ReadDir(filepath.Join(data, "secrets"))
		for _, f := range files {
			status.Secrets = append(status.Secrets, f.Name())
		}
		return status, nil
	}
	if r.Op == "uninstall" {
		if err := systemctl(ctx, "disable", "--now", unit); err != nil {
			return status, err
		}
		if err := os.Remove(unitFile); err != nil {
			return status, err
		}
		if err := systemctl(ctx, "daemon-reload"); err != nil {
			return status, err
		}
		if r.KeepData {
			for _, path := range []string{"secrets", "credentials", r.Project + ".yaml"} {
				if err := os.RemoveAll(filepath.Join(data, path)); err != nil {
					return status, err
				}
			}
			if err := os.Rename(data, root+"-data-"+time.Now().Format("20060102-150405")); err != nil {
				return status, err
			}
		}
		return status, os.RemoveAll(root)
	}
	if r.Op != "install" && r.Op != "configure" && r.Op != "upgrade" {
		return status, errors.New("unknown management operation")
	}
	previous := l.host
	if r.Op == "upgrade" {
		if r.Major < 0 {
			return status, errors.New("invalid major")
		}
		l.host.Major = r.Major
	}
	version, err := l.newest(ctx)
	if r.Op == "configure" && (err != nil || l.isBad(version)) {
		version = l.good()
		if version == "" {
			var last managed.Status
			if err := managed.Load(filepath.Join(l.dir, "status"), &last); err != nil {
				return status, err
			}
			version = last.Version
		}
		if parse(version) == nil {
			return status, errors.New("no installed runtime")
		}
	} else if err != nil {
		return status, err
	}
	if l.isBad(version) {
		return status, errors.New("the selected version previously failed to start")
	}
	if err := l.fetch(ctx, version); err != nil {
		return status, err
	}
	if r.Op != "install" {
		backup, err := backupSettings(root, r.Project)
		if err != nil {
			return status, err
		}
		defer os.RemoveAll(backup)
		if l.request("POST", "drain") {
			for !l.idle() {
				select {
				case <-ctx.Done():
					return status, ctx.Err()
				case <-time.After(time.Second):
				}
			}
		}
		if err := systemctl(ctx, "stop", unit); err != nil {
			return status, err
		}
		defer func() {
			if failure == nil {
				return
			}
			rollback, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := systemctl(rollback, "stop", unit); err != nil {
				failure = errors.Join(failure, err)
				return
			}
			if err := restoreSettings(root, backup, r.Project); err != nil {
				failure = errors.Join(failure, err)
				return
			}
			if err := managed.Save(hostFile, previous); err != nil {
				failure = errors.Join(failure, err)
				return
			}
			failure = errors.Join(failure, systemctl(rollback, "start", unit))
		}()
	}
	if r.Op != "upgrade" {
		if err := writeSettings(root, r); err != nil {
			return status, err
		}
	}
	if err := managed.Save(hostFile, l.host); err != nil {
		return status, err
	}
	if r.Op == "install" {
		if err := os.MkdirAll(filepath.Dir(unitFile), 0700); err != nil {
			return status, err
		}
		args := r.Project
		if r.Instance != "" {
			args += " " + r.Instance
		}
		service := fmt.Sprintf("[Unit]\nDescription=%s server\n[Service]\nExecStart=%%h/.%s/managed/launcher serve %s\nRestart=on-failure\nRestartSec=10\nTimeoutStopSec=90\nUMask=0077\n[Install]\nWantedBy=default.target\n", r.Installation(), r.Installation(), args)
		if err := managed.Write(unitFile, []byte(service)); err != nil {
			return status, err
		}
		if err := systemctl(ctx, "daemon-reload"); err != nil {
			return status, err
		}
		if err := systemctl(ctx, "enable", unit); err != nil {
			return status, err
		}
	}
	if err := systemctl(ctx, "start", unit); err != nil {
		return status, err
	}
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if l.healthy(version) {
			status.Host = l.host
			status.Version = version
			return status, nil
		}
		select {
		case <-ctx.Done():
			return status, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return status, errors.New("server did not start; check the service log")
}

func settingsFiles(root, project string) []string {
	paths := []string{"settings", filepath.Join("data", project+".yaml")}
	dir := filepath.Join("data", "secrets")
	files, _ := os.ReadDir(filepath.Join(root, dir))
	for _, f := range files {
		paths = append(paths, filepath.Join(dir, f.Name()))
	}
	return paths
}
func backupSettings(root, project string) (string, error) {
	backup, err := os.MkdirTemp(root, "settings-")
	if err != nil {
		return "", err
	}
	for _, path := range settingsFiles(root, project) {
		b, err := os.ReadFile(filepath.Join(root, path))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			os.RemoveAll(backup)
			return "", err
		}
		dest := filepath.Join(backup, path)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			os.RemoveAll(backup)
			return "", err
		}
		if err := managed.Write(dest, b); err != nil {
			os.RemoveAll(backup)
			return "", err
		}
	}
	return backup, nil
}
func restoreSettings(root, backup, project string) error {
	for _, path := range settingsFiles(root, project) {
		if err := os.Remove(filepath.Join(root, path)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, path := range settingsFiles(backup, project) {
		b, err := os.ReadFile(filepath.Join(backup, path))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := managed.Write(filepath.Join(root, path), b); err != nil {
			return err
		}
	}
	return nil
}

func randBytes() []byte { b := make([]byte, 32); rand.Read(b); return b }

func systemctl(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func writeSettings(root string, r managed.Request) error {
	data := filepath.Join(root, "data")
	secrets := filepath.Join(data, "secrets")
	if err := os.MkdirAll(secrets, 0700); err != nil {
		return err
	}
	for _, key := range r.Clear {
		if !namePattern.MatchString(key) {
			return errors.New("invalid secret name")
		}
		if err := os.Remove(filepath.Join(secrets, key)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for key, value := range r.Secrets {
		if !namePattern.MatchString(key) || slices.Contains(r.Clear, key) {
			return errors.New("invalid secret name")
		}
		if err := managed.Write(filepath.Join(secrets, key), []byte(value)); err != nil {
			return err
		}
	}
	if r.Config != "" {
		if err := managed.Write(filepath.Join(data, r.Project+".yaml"), []byte(r.Config)); err != nil {
			return err
		}
	}
	return managed.Save(filepath.Join(root, "settings"), r.Settings)
}
