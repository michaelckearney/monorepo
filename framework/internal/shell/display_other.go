//go:build !linux

package shell

// displayMissing is nil: macOS and Windows always have a display, and the
// libraries a window needs.
func displayMissing() error { return nil }
