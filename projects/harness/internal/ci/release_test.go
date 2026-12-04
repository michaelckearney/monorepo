package ci

import "testing"

func TestNext(t *testing.T) {
	for _, c := range []struct {
		last, name string
		major      int
		want       string
	}{
		{"", "harbor", -1, "v0.1.0"},
		{"harbor/v0.2.15", "harbor", -1, "v0.3.0"},
		{"", "harness", 1, "v1.0.0"},
		{"harness/v1.4.0", "harness", 1, "v1.5.0"},
		{"harness/v1.4.0", "harness", 2, "v2.0.0"},
	} {
		if got := next(c.last, c.name, c.major); got != c.want {
			t.Errorf("next(%q, %d) = %s, want %s", c.last, c.major, got, c.want)
		}
	}
}
