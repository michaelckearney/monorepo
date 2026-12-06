//go:build !windows

package ci

import (
	"os"
	"syscall"
)

// groupOf is the group that owns a file, such as Docker's socket.
func groupOf(path string) (uint32, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	return st.Sys().(*syscall.Stat_t).Gid, true
}
