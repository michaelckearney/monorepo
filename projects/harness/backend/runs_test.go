package backend

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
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

func TestReady(t *testing.T) {
	// The container finishing is ready, and is passed on.
	exited := make(chan error, 1)
	exited <- nil
	if err := ready(context.Background(), exited, 1); err != nil {
		t.Fatal(err)
	}
	if err := <-exited; err != nil {
		t.Fatal(err)
	}
	// Failing is not.
	exited <- errors.New("exit status 1")
	if err := ready(context.Background(), exited, 1); err == nil {
		t.Fatal("a failed container command was ready")
	}
	// Answering on the port is, while it runs.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := ready(ctx, make(chan error, 1), ln.Addr().(*net.TCPAddr).Port); err != nil {
		t.Fatal(err)
	}
}

func TestRunStop(t *testing.T) {
	r := runs.add(apiPlan("p", "b"))
	stopped := 0
	r.onStop(func() { stopped++ })
	// A second run of the same branch stops the first.
	r2 := runs.add(apiPlan("p", "b"))
	time.Sleep(50 * time.Millisecond)
	if stopped != 1 || r.onStop(func() {}) {
		t.Fatalf("the first run was not stopped: %d", stopped)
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
