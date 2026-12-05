//go:build !windows

package fixture

import (
	"os/exec"
	"syscall"
)

// ownGroup starts cmd in a process group of its own, so what it starts
// stops with it.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// signalGroup sends sig to the process group pid leads; 0 asks whether it
// still runs.
func signalGroup(pid int, sig syscall.Signal) error { return syscall.Kill(-pid, sig) }
