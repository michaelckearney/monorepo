package config

import "testing"

func TestProjectRun(t *testing.T) {
	p, err := ParseProject("a", []byte("run:\n  modes: [dev]\n  container: make\n  host: harness open out\n"))
	if err != nil || p.Run.Container != "make" || p.Run.Host != "harness open out" || p.Run.Modes[0] != "dev" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []string{"run:\n  modes: [dev]\n", "run:\n  container: make\n", "run:\n  command: go run .\n  modes: [dev]\n"} {
		if _, err := ParseProject("a", []byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
