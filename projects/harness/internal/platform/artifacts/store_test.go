package artifacts

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateSnapshotAndVerifiedCache(t *testing.T) {
	ctx := context.Background()
	store := Disk{Root: t.TempDir()}
	file, err := store.Put(ctx, "issues/171/saved/unit.log", strings.NewReader("passed"))
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	local, err := Materialize(ctx, store, cache, file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(local)
	if err != nil || string(data) != "passed" {
		t.Fatalf("cache %q %v", data, err)
	}
	alias := file
	alias.Path = "discord/thread-8/message-42/unit.log"
	if other, err := Materialize(ctx, store, cache, alias); err != nil || other != local {
		t.Fatal(other, err)
	}
	if err := os.WriteFile(filepath.Join(store.Root, "blobs", file.Digest), []byte("failed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Materialize(ctx, store, t.TempDir(), file); err == nil {
		t.Fatal("accepted corrupt bytes")
	}
	file.Path = "../other"
	if err := store.Read(ctx, file, &bytes.Buffer{}); err == nil {
		t.Fatal("accepted invalid path")
	}
}
