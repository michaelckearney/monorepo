package artifacts

import (
	"context"
	"fmt"
	"log"
	"strings"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

type mount struct {
	view   *View
	root   *fs.Inode
	helper *helper
}

func (m *mount) serve(fd int) error {
	// The kernel connection stays on the host. The helper only owns the
	// mount, and never receives the store, cache, or session credentials.
	m.root = &fs.Inode{}
	_, err := fs.Mount(fmt.Sprintf("/dev/fd/%d", fd), m.root, &fs.Options{
		MountOptions: fuse.MountOptions{FsName: "harness-artifacts"},
	})
	return err
}

func (m *mount) close() error { return m.helper.close() }

type node struct {
	fs.Inode
	file File
	view *View
}

func (m *mount) add(f File) {
	parent := m.root
	parts := strings.Split(f.Path, "/")
	for _, part := range parts[:len(parts)-1] {
		child := parent.GetChild(part)
		if child == nil {
			child = parent.NewPersistentInode(context.Background(), &fs.Inode{}, fs.StableAttr{Mode: syscall.S_IFDIR})
			parent.AddChild(part, child, false)
		}
		parent = child
	}
	n := &node{file: f, view: m.view}
	child := parent.NewPersistentInode(context.Background(), n, fs.StableAttr{Mode: syscall.S_IFREG})
	parent.AddChild(parts[len(parts)-1], child, false)
}

func (n *node) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Size = uint64(n.file.Size)
	out.Mode = syscall.S_IFREG | 0444
	return 0
}

func (n *node) Open(_ context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	if flags&syscall.O_ACCMODE != syscall.O_RDONLY {
		return nil, 0, syscall.EROFS
	}
	return nil, fuse.FOPEN_KEEP_CACHE, 0
}

func (n *node) Read(ctx context.Context, _ fs.FileHandle, dst []byte, offset int64) (fuse.ReadResult, syscall.Errno) {
	n.view.mu.Lock()
	defer n.view.mu.Unlock()
	name, err := n.view.Local(ctx, n.file)
	if err != nil {
		log.Printf("reading %s: %v", n.file.Path, err)
		return nil, syscall.EIO
	}
	fd, err := unix.Open(name, unix.O_RDONLY, 0)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	defer unix.Close(fd)
	count, err := unix.Pread(fd, dst, offset)
	return fuse.ReadResultData(dst[:count]), fs.ToErrno(err)
}
