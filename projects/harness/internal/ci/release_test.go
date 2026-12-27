package ci

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNext(t *testing.T) {
	for _, c := range []struct {
		last, name string
		titles     []string
		want       string
	}{
		{"", "harbor", []string{"feat: x"}, "v0.1.0"},
		{"harbor/v0.2.15", "harbor", []string{"fix(harbor): y (#3)", "docs: z (#4)"}, "v0.2.16"},
		{"harbor/v0.2.15", "harbor", []string{"fix: y (#3)", "feat(harbor): x (#5)"}, "v0.3.0"},
		{"harbor/v0.2.15", "harbor", []string{"feat!: x (#5)", "fix: y"}, "v1.0.0"},
		{"harness/v1.4.0", "harness", []string{"feat(harness): x (#9)"}, "v1.5.0"},
		{"harness/v1.4.0", "harness", []string{"chore: y"}, "v1.4.1"},
		{"harness/v1.4.0", "harness", []string{"feat!: x"}, "v2.0.0"},
	} {
		if got := next(c.last, c.name, bump(c.titles)); got != c.want {
			t.Errorf("next(%q, %q) = %s, want %s", c.last, c.titles, got, c.want)
		}
	}
}

func TestChanged(t *testing.T) {
	all := []string{"harbor", "harness"}
	for _, c := range []struct {
		files []string
		want  string
	}{
		{[]string{"projects/harbor/a.go", "projects/harbor/b/c.go"}, "[harbor]"},
		{[]string{"projects/harbor/a.go", "projects/harness/x"}, "[harbor harness]"},
		{[]string{"projects/harbor/a.go", "framework/ui/x.ts"}, "[harbor harness]"},
		{[]string{"repo.yaml"}, "[harbor harness]"},
		{[]string{"projects/gone/x"}, "[harbor harness]"},
		{nil, "[harbor harness]"},
	} {
		if got := fmt.Sprint(changed(c.files, all)); got != c.want {
			t.Errorf("changed(%q) = %s, want %s", c.files, got, c.want)
		}
	}
}

func TestReadAssetsUsesPublishedNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "executable"), []byte("artifact"), 0o755); err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(dir, "result.json")
	for _, tc := range []struct {
		manifest string
		wantErr  bool
	}{
		{`{"artifacts":[{"path":"executable","name":"runtime-linux-arm64"}]}`, false},
		{`{"artifacts":[{"path":"../executable","name":"runtime-linux-arm64"}]}`, true},
		{`{"artifacts":[{"path":"executable","name":"SHA256SUMS"}]}`, true},
		{`{"artifacts":[{"path":"executable","name":"dup"},{"path":"executable","name":"dup"}]}`, true},
	} {
		if err := os.WriteFile(result, []byte(tc.manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		assets, err := readAssets(dir, result)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%s: %v", tc.manifest, err)
		}
		if !tc.wantErr && filepath.Base(assets["runtime-linux-arm64"]) != "executable" {
			t.Fatalf("published assets = %v", assets)
		}
	}
}

func TestRepositoryFormatDoesNotTriggerServerRelease(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "--allow-empty", "-m", "existing"},
		{"tag", "harness/v1.4.0"},
	} {
		if _, err := git(root, args...); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{"projects/harness", "framework"}
	if err := os.WriteFile(filepath.Join(root, "repo.yaml"), []byte("version: 2"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := git(root, "add", "repo.yaml"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "feat!: repository format"); err != nil {
		t.Fatal(err)
	}
	if !releaseCurrent(root, "harness/v1.4.0", "HEAD", paths) {
		t.Fatal("a repository format change triggered a server release")
	}
}
