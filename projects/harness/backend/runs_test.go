package backend

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

func TestUntar(t *testing.T) {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	add := func(h *tar.Header, body string) {
		h.Size = int64(len(body))
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	add(&tar.Header{Name: "projects/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	add(&tar.Header{Name: "projects/a/run.sh", Typeflag: tar.TypeReg, Mode: 0o755}, "echo hi")
	add(&tar.Header{Name: "../escape", Typeflag: tar.TypeReg, Mode: 0o644}, "no")
	add(&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "projects/a/run.sh"}, "")
	add(&tar.Header{Name: "out", Typeflag: tar.TypeSymlink, Linkname: "../../etc/passwd"}, "")
	w.Close()

	dir := t.TempDir()
	if err := untar(&b, dir); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "projects/a/run.sh"))
	if err != nil || fi.Mode()&0o100 == 0 {
		t.Fatalf("run.sh: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape")); err == nil {
		t.Fatal("a path outside the folder was written")
	}
	if got, _ := os.Readlink(filepath.Join(dir, "link")); got != "projects/a/run.sh" {
		t.Fatalf("link: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, "out")); err == nil {
		t.Fatal("a link out of the folder was made")
	}
}

func TestExecute(t *testing.T) {
	t.Setenv("DESKTOP_DATA_DIR", t.TempDir())
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	w.WriteHeader(&tar.Header{Name: "projects/p/greeting", Typeflag: tar.TypeReg, Mode: 0o644, Size: 2})
	w.Write([]byte("hi"))
	w.Close()
	sh := tarShell(b.Bytes())

	p := api.RunPlan{Project: "p", Branch: "b", Mode: "dev", SHA: "abcdef0", Source: "x", Image: "img:1",
		Command: `echo "$(cat greeting) $HARNESS_MODE $HARNESS_IMAGE $(basename "$HARNESS_SRC")"`}
	r := runs.add(p)
	r.finish(execute(r, sh, p))
	if st := runs.state(r.r.ID); st.Result != "ok" || !strings.Contains(st.Output, "hi dev img:1 src") {
		t.Fatalf("%+v", st)
	}

	// Stop ends the command, and what it started.
	p.Command = "sleep 60 & wait"
	r = runs.add(p)
	done := make(chan error, 1)
	go func() { done <- execute(r, sh, p) }()
	for !strings.Contains(runs.state(r.r.ID).Output, "$ sleep") {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	r.stop()
	select {
	case err := <-done:
		r.finish(err)
		if st := runs.state(r.r.ID); st.Result != "stopped" {
			t.Fatalf("%+v", st)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not end the command")
	}

	// A failing command fails the run.
	p.Command = "exit 3"
	r = runs.add(p)
	if err := execute(r, sh, p); err == nil {
		t.Fatal("exit 3 was ok")
	}
}

type tarShell []byte

func (t tarShell) Get(string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(t))}, nil
}
func (tarShell) Confirm(string, string, string) bool { return true }

func TestRunStop(t *testing.T) {
	r := runs.add(apiPlan("p", "b"))
	var stopped atomic.Int32
	r.onStop(func() { stopped.Add(1) })
	// A second run of the same branch stops the first.
	r2 := runs.add(apiPlan("p", "b"))
	time.Sleep(50 * time.Millisecond)
	if stopped.Load() != 1 || r.onStop(func() {}) {
		t.Fatalf("the first run was not stopped: %d", stopped.Load())
	}
	r.finish(nil)
	if st := runs.state(r.r.ID); !st.Done || st.Result != "stopped" {
		t.Fatalf("state: %+v", st)
	}
	r2.finish(errors.New("boom"))
	if st := runs.state(r2.r.ID); st.Result != "boom" {
		t.Fatalf("state: %+v", st)
	}
}

func apiPlan(project, branch string) api.RunPlan {
	return api.RunPlan{Project: project, Branch: branch, Mode: "dev"}
}
