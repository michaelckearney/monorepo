package config

import "testing"

func TestProjectRun(t *testing.T) {
	p, err := ParseProject("a", []byte("run:\n  modes: [dev]\n  command: make\n"))
	if err != nil || p.Run.Command != "make" || p.Run.Modes[0] != "dev" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []string{"run:\n  modes: [dev]\n", "run:\n  command: make\n", "run:\n  modes: [dev]\n  container: make\n"} {
		if _, err := ParseProject("a", []byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
