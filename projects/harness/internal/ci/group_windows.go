package ci

// groupOf is the group that owns a file: Windows has none. harness ci runs
// on Linux; the desktop app, which has it too, builds for Windows.
func groupOf(string) (uint32, bool) { return 0, false }
