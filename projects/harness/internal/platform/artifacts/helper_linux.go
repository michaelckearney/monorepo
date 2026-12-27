package artifacts

import (
	"fmt"
	"io"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// MountCommand is the private entry point for the Docker helper. It can
// only mount at the fixed target in its own namespace.
func MountCommand(args []string) (int, bool) {
	if len(args) != 1 || args[0] != "artifact-mount" {
		return 0, false
	}
	if err := runHelper(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1, true
	}
	return 0, true
}

func runHelper() (err error) {
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: "/mnt/control", Net: "unix"})
	if err != nil {
		return err
	}
	defer conn.Close()
	fd, err := unix.Open("/dev/fuse", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	// Docker's root daemon must be able to bind the mount for the agent.
	// The session directory is private and the kernel checks file modes.
	flags := uintptr(unix.MS_RDONLY | unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC)
	options := fmt.Sprintf("fd=%d,rootmode=40000,user_id=0,group_id=0,allow_other,default_permissions", fd)
	if err := unix.Mount("harness-artifacts", "/mnt/files", "fuse.harness-artifacts", flags, options); err != nil {
		unix.Close(fd)
		return err
	}
	defer func() {
		if unmount := unix.Unmount("/mnt/files", unix.MNT_DETACH); err == nil {
			err = unmount
		}
	}()
	_, _, err = conn.WriteMsgUnix([]byte{1}, unix.UnixRights(fd), nil)
	unix.Close(fd)
	if err != nil {
		return err
	}
	// EOF also covers a server crash. A killed helper is reaped on startup.
	_, err = io.Copy(io.Discard, conn)
	return err
}

func receiveFD(conn *net.UnixConn) (int, error) {
	rights := make([]byte, unix.CmsgSpace(4))
	n, oob, flags, _, err := conn.ReadMsgUnix(make([]byte, 1), rights)
	if err != nil {
		return -1, err
	}
	messages, err := unix.ParseSocketControlMessage(rights[:oob])
	if err != nil {
		return -1, err
	}
	if len(messages) != 1 || n != 1 || flags&unix.MSG_CTRUNC != 0 {
		return -1, fmt.Errorf("expected one FUSE descriptor")
	}
	fds, err := unix.ParseUnixRights(&messages[0])
	if err != nil {
		return -1, err
	}
	if len(fds) != 1 {
		for _, fd := range fds {
			unix.Close(fd)
		}
		return -1, fmt.Errorf("expected one FUSE descriptor")
	}
	unix.CloseOnExec(fds[0])
	return fds[0], nil
}
