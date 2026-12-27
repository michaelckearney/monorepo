package main

import (
	"context"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsKeepAndClearSecrets(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	r := managed.Request{Op: "configure", Host: host{Project: "harness"}, Secrets: map[string]string{"github_app_id": "private", "codex_auth": "token"}, Settings: map[string]string{"git": "github"}}
	if err := writeSettings(root, r); err != nil {
		t.Fatal(err)
	}
	backup, err := backupSettings(root, "harness")
	if err != nil {
		t.Fatal(err)
	}
	r.Secrets = map[string]string{"codex_auth": "next"}
	r.Clear = []string{"github_app_id"}
	if err := writeSettings(root, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "data", "secrets", "github_app_id")); !os.IsNotExist(err) {
		t.Fatal("secret still present")
	}
	if err := restoreSettings(root, backup, "harness"); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"github_app_id": "private", "codex_auth": "token"} {
		raw, err := os.ReadFile(filepath.Join(root, "data", "secrets", k))
		if err != nil || string(raw) != want {
			t.Fatal("secret rollback failed")
		}
	}
}

func TestUninstallRequiresOwnedInstallation(t *testing.T) {
	l := &launcher{}
	if _, err := l.manage(context.Background(), t.TempDir(), managed.Request{Op: "uninstall", Host: host{Project: "harness"}}); err == nil {
		t.Fatal("uninstall without manifest")
	}
}
