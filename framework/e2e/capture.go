package e2e

import (
	"context"
	"encoding/json"
	"github.com/michaelckearney/monorepo/framework/evidence"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
)

type recording struct {
	dir     string
	started time.Time
	points  map[string]int64
}

var recordings sync.Map

func newCapture(t testing.TB, opts *playwright.BrowserNewContextOptions) *recording {
	t.Helper()
	root := os.Getenv("HARNESS_E2E_CAPTURE")
	if root == "" {
		return nil
	}
	dir := filepath.Join(root, galleryName(t.Name()))
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatalf("create scenario %s: %v", dir, err)
	}
	opts.RecordVideo = &playwright.RecordVideo{Dir: playwright.String(dir), Size: opts.Viewport}
	return &recording{dir: dir, points: map[string]int64{}}
}

func (r *recording) start(t testing.TB, page playwright.Page) {
	recordings.Store(page, r)
	t.Cleanup(func() { recordings.Delete(page) })
}

// Checkpoint labels a state the test has already asserted. It costs nothing
// outside CI. Names are unique per page, between the automatic start and end.
func Checkpoint(t testing.TB, page playwright.Page, name string) {
	t.Helper()
	if v, ok := recordings.Load(page); ok {
		if name == "start" || name == "end" {
			t.Fatalf("reserved checkpoint %q", name)
		}
		v.(*recording).mark(t, page, name)
	}
}

func (r *recording) mark(t testing.TB, page playwright.Page, name string) {
	t.Helper()
	if name == "" || safeName(name) != name {
		t.Fatalf("invalid checkpoint %q", name)
	}
	if _, ok := r.points[name]; ok {
		t.Fatalf("duplicate checkpoint %q", name)
	}
	// Wait for the asserted state to paint before marking the video.
	if _, err := page.Evaluate("() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))"); err != nil {
		t.Fatal(err)
	}
	r.points[name] = time.Since(r.started).Milliseconds()
	if _, err := page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(filepath.Join(r.dir, "screenshots", name+".png"))}); err != nil {
		t.Fatal(err)
	}
}

func (r *recording) save(t testing.TB, page playwright.Page) {
	video := page.Video()
	if video == nil {
		t.Error("no video for scenario")
		return
	}
	name, err := video.Path()
	if err == nil {
		err = os.Rename(name, filepath.Join(r.dir, "scenario.webm"))
	}
	if err != nil {
		t.Error(err)
		return
	}
	if !t.Failed() {
		if err := evidence.Align(context.Background(), r.dir, r.points); err != nil {
			t.Error(err)
			return
		}
	}
	data, err := json.Marshal(r.points)
	if err == nil {
		err = os.WriteFile(filepath.Join(r.dir, "checkpoints.json"), data, 0644)
	}
	if err != nil {
		t.Error(err)
	}
}
