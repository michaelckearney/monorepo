package artifacts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLazyRead(t *testing.T) {
	ctx := context.Background()
	store := Disk{Root: t.TempDir()}
	file, err := store.Put(ctx, "discord/thread-8/message-42/completed-list.png", strings.NewReader("picture"))
	if err != nil {
		t.Fatal(err)
	}
	cache, dir := t.TempDir(), t.TempDir()
	view, err := NewView(store, cache, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.Mount(); err != nil {
		t.Fatal(err)
	}
	if view.mount == nil {
		t.Skip("worker has no FUSE mount")
	}
	defer view.Close()
	if err := view.Add(ctx, file); err != nil {
		t.Fatal(err)
	}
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
	data, err := os.ReadFile(name)
	if err != nil || string(data) != "picture" {
		t.Fatal(string(data), err)
	}
	if _, err := os.Stat(filepath.Join(cache, file.Digest)); err != nil {
		t.Fatal(err)
	}
}
