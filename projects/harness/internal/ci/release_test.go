package ci

import (
	"fmt"
	"testing"
)

func TestNext(t *testing.T) {
	for _, c := range []struct {
		last, name string
		repoMajor  int
		titles     []string
		want       string
	}{
		{"", "harbor", -1, []string{"feat: x"}, "v0.1.0"},
		{"harbor/v0.2.15", "harbor", -1, []string{"fix(harbor): y (#3)", "docs: z (#4)"}, "v0.2.16"},
		{"harbor/v0.2.15", "harbor", -1, []string{"fix: y (#3)", "feat(harbor): x (#5)"}, "v0.3.0"},
		{"harbor/v0.2.15", "harbor", -1, []string{"feat!: x (#5)", "fix: y"}, "v1.0.0"},
		{"", "harness", 1, []string{"fix: y"}, "v1.0.0"},
		{"harness/v1.4.0", "harness", 1, []string{"feat(harness): x (#9)"}, "v1.5.0"},
		{"harness/v1.4.0", "harness", 1, []string{"chore: y"}, "v1.4.1"},
		{"harness/v1.4.0", "harness", 1, []string{"feat!: x"}, "v1.5.0"},
		{"harness/v1.4.0", "harness", 2, []string{"feat!: x"}, "v2.0.0"},
	} {
		if got := next(c.last, c.name, c.repoMajor, bump(c.titles)); got != c.want {
			t.Errorf("next(%q, %d, %q) = %s, want %s", c.last, c.repoMajor, c.titles, got, c.want)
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
