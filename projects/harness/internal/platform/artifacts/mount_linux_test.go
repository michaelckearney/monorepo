package artifacts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if code, ok := MountCommand(os.Args[1:]); ok {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func mountedView(t *testing.T, store Disk, sessions string) *View {
	t.Helper()
	ctx := t.Context()
	session := filepath.Join(sessions, "s1")
	if err := os.Mkdir(session, 0700); err != nil {
		t.Fatal(err)
	}
	view, err := NewView(store, t.TempDir(), session)
	if err != nil {
		t.Fatal(err)
	}
	client, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rt := workspace.Runtime{Bin: "docker"}
	if err := view.Mount(ctx, rt, "harness.test=artifacts", client); err != nil {
		t.Fatal(err)
	}
	if view.mount == nil {
		if os.Getenv("HARNESS_REQUIRE_FUSE") != "" {
			t.Fatal("worker has no FUSE mount")
		}
		t.Skip("worker has no Docker FUSE mount")
	}
	t.Cleanup(func() {
		if err := view.Close(); err != nil {
			t.Error(err)
		}
	})
	return view
}

func TestLazyRead(t *testing.T) {
	ctx := t.Context()
	store := Disk{Root: t.TempDir()}
	view := mountedView(t, store, t.TempDir())
	dir, cache := view.Dir(), view.cache
	file, err := store.Put(ctx, "discord/thread-8/message-42/completed-list.png", strings.NewReader("picture"))
	if err != nil {
		t.Fatal(err)
	}
	if err := view.Add(ctx, file); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	run := func(script string) string {
		t.Helper()
		out.Reset()
		err := view.mount.helper.rt.Run(ctx, workspace.Spec{
			Name:  view.mount.helper.name + "-agent",
			Label: "harness.test=artifacts", Image: helperImage,
			Mounts: []workspace.Mount{{Host: dir, Container: "/work/.harness/files", ReadOnly: true}},
			Cmd:    []string{"sh", "-ec", script, "sh", "/work/.harness/files/" + file.Path},
		}, &out)
		if err != nil {
			t.Fatal(out.String(), err)
		}
		return out.String()
	}
	run(`ls -l "$1" && test ! -w "$1"`)
	name := filepath.Join(dir, file.Path)
	entries, err := os.ReadDir(filepath.Dir(name))
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	st, err := os.Stat(name)
	if err != nil || st.Size() != file.Size {
		t.Fatal(st, err)
	}
	if _, err := os.Stat(filepath.Join(cache, file.Digest)); !os.IsNotExist(err) {
		t.Fatal("metadata fetched bytes")
	}
	if data := run(`cat "$1"`); data != "picture" {
		t.Fatal(data)
	}
	if _, err := os.Stat(filepath.Join(cache, file.Digest)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(store.Root, "blobs", file.Digest)); err != nil {
		t.Fatal(err)
	}
	alias := file
	alias.Path = "issues/171/description/shot.png"
	if err := view.Add(ctx, alias); err != nil {
		t.Fatal(err)
	}
	file = alias
	if data := run(`cat "$1"`); data != "picture" {
		t.Fatal(data)
	}
	if err := view.Close(); err != nil {
		t.Fatal(err)
	}
	assertDetached(t, dir)
}

func assertDetached(t *testing.T, dir string) {
	t.Helper()
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil || st.Type == unix.FUSE_SUPER_MAGIC {
		t.Fatalf("mount survived cleanup: %x %v", st.Type, err)
	}
}

func TestRecoverKilledHelper(t *testing.T) {
	sessions := t.TempDir()
	view := mountedView(t, Disk{Root: t.TempDir()}, sessions)
	h := view.mount.helper
	h.rt.Stop(h.name)
	if err := Recover(t.Context(), h.rt, h.label, sessions); err != nil {
		t.Fatal(err)
	}
	assertDetached(t, view.Dir())
}
