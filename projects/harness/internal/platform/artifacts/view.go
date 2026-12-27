package artifacts

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

// View is one session's read-only directory. Only the host can see the
// cache and store. Adding an alias never changes an existing path.
type View struct {
	mu         sync.Mutex
	store      platform.Artifacts
	cache, dir string
	files      map[string]File
	mount      *mount
}

func filesDir(session string) string {
	return filepath.Join(session, "artifacts", "files")
}

func NewView(store platform.Artifacts, cache, session string) (*View, error) {
	dir := filesDir(session)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	return &View{store: store, cache: cache, dir: dir, files: make(map[string]File)}, nil
}

// Mount runs before any grants are added. A failed probe can fall back to
// eager files only after the helper has detached its mount.
func (v *View) Mount(ctx context.Context, rt workspace.Runtime, label, client string) error {
	m, err := tryMount(ctx, v, rt, label, client)
	if err != nil {
		if cleanup := detach(ctx, rt, label, v.dir); cleanup != nil {
			return fmt.Errorf("mounting artifacts: %v, cleanup: %w", err, cleanup)
		}
		log.Printf("harness: materializing session artifacts: %v", err)
		return nil
	}
	v.mount = m
	return nil
}

func (v *View) Dir() string { return v.dir }

// Recover runs after stopping this server's containers. A helper killed
// along with its server may have left a mount in the host namespace.
func Recover(ctx context.Context, rt workspace.Runtime, label, sessions string) error {
	entries, err := os.ReadDir(sessions)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filesDir(filepath.Join(sessions, entry.Name()))
		if err := detach(ctx, rt, label, dir); err != nil {
			return err
		}
	}
	return nil
}

func (v *View) Close() error {
	if v.mount == nil {
		return nil
	}
	m := v.mount
	v.mount = nil
	return m.close()
}

func (v *View) Add(ctx context.Context, f File) error {
	if err := Verify(f); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if old, ok := v.files[f.Path]; ok {
		if old.Digest != f.Digest {
			return fmt.Errorf("artifact path already in use: %s", f.Path)
		}
		return nil
	}
	if v.mount != nil {
		v.mount.add(f)
	} else {
		// A host without FUSE still gives every agent exactly the same paths.
		src, err := Materialize(ctx, v.store, v.cache, f)
		if err != nil {
			return err
		}
		dst := filepath.Join(v.dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		if err := os.Link(src, dst); err != nil {
			return err
		}
	}
	v.files[f.Path] = f
	return nil
}

func (v *View) Lookup(name string) (File, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f, ok := v.files[name]
	return f, ok
}

func (v *View) Local(ctx context.Context, f File) (string, error) {
	return Materialize(ctx, v.store, v.cache, f)
}
