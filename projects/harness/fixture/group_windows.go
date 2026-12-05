package fixture

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// ownGroup does nothing on Windows, which has no process groups.
func ownGroup(cmd *exec.Cmd) {}

// signalGroup stops the process pid on Windows, for any signal but 0,
// which it cannot answer.
func signalGroup(pid int, sig syscall.Signal) error {
	if sig == 0 {
		return errors.New("not on Windows")
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
