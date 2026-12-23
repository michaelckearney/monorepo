package site

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxCommand(t *testing.T) {
	r := &Release{Tag: "harness/v2.0.0"}
	for _, arch := range []string{"amd64", "arm64"} {
		name := "harness-desktop-linux-" + arch
		r.Assets = append(r.Assets, Asset{Name: name, URL: "https://github.com/example/repo/releases/download/" + r.Tag + "/" + name, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(arch)))})
	}
	page := string(downloads(r, "harness"))
	if docker, copyAt := strings.Index(page, "Docker"), strings.Index(page, "Copy Linux command"); docker < 0 || copyAt < docker {
		t.Fatal(page)
	}
	home := t.TempDir()
	for name, body := range map[string]string{
		"uname": `case "$1" in -s) echo "$OS";; -m) echo "$ARCH";; esac`,
		"curl":  `printf %s "${BAD:-${4##*-}}" > "$6"`,
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("#!/bin/sh\n"+body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		os, arch, bad, want string
		ok                  bool
	}{
		{"Linux", "x86_64", "", "amd64", true},
		{"Linux", "aarch64", "", "arm64", true},
		{"Linux", "x86_64", "bad", "arm64", false},
		{"Linux", "i686", "", "arm64", false},
		{"Darwin", "x86_64", "", "arm64", false},
	} {
		cmd := exec.Command("sh", "-c", linuxCommand(r, "harness"))
		cmd.Env = []string{"HOME=" + home, "PATH=" + home + ":" + os.Getenv("PATH"), "OS=" + tc.os, "ARCH=" + tc.arch, "BAD=" + tc.bad}
		if out, err := cmd.CombinedOutput(); (err == nil) != tc.ok {
			t.Fatalf("%+v: %v %s", tc, err, out)
		}
		b, err := os.ReadFile(filepath.Join(home, ".local/bin/harness"))
		if err != nil || string(b) != tc.want {
			t.Fatalf("%+v: %s %v", tc, b, err)
		}
	}
	r.Assets[0].Digest = ""
	r.Assets[1].URL += "'"
	if linuxCommand(r, "harness") != "" {
		t.Fatal("unsafe command")
	}
}
