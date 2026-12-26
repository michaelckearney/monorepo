package artifacts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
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

func NewView(store platform.Artifacts, cache, dir string) (*View, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	return &View{store: store, cache: cache, dir: dir, files: make(map[string]File)}, nil
}

func (v *View) Mount() error {
	m, err := tryMount(v)
	if err != nil {
		return err
	}
	v.mount = m
	return nil
}

func (v *View) Close() error {
	if v.mount != nil {
		return v.mount.close()
	}
	return nil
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
