//go:build linux

package shell

import (
	"errors"
	"os"

	"github.com/ebitengine/purego"
)

// displayMissing says why the shell can't show a window here, if it can't:
// on Linux, it needs a display, and GTK 4 and WebKitGTK 6.0, which Wails
// loads when the window opens. Without them, Wails would crash.
func displayMissing() error {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("there is no display to show the window on")
	}
	for _, lib := range []string{"libgtk-4.so.1", "libwebkitgtk-6.0.so.4"} {
		h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return errors.New("the window needs GTK 4 and WebKitGTK 6.0, and " + lib + " is not installed")
		}
		purego.Dlclose(h)
	}
	return nil
}
