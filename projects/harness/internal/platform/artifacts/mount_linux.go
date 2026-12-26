package artifacts

import (
	"context"
	"log"
	"os"
	"strings"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

type mount struct {
	view   *View
	root   *fs.Inode
	server *fuse.Server
}

func tryMount(v *View) (*mount, error) {
	if _, err := os.Stat("/dev/fuse"); err != nil {
		return nil, nil
	}
	root := &fs.Inode{}
	server, err := fs.Mount(v.dir, root, &fs.Options{MountOptions: fuse.MountOptions{FsName: "harness-artifacts", Options: []string{"ro", "noexec", "nodev", "nosuid"}}})
	if err != nil {
		log.Printf("FUSE unavailable, materializing this session's artifacts: %v", err)
		return nil, nil
	}
	return &mount{v, root, server}, nil
}
func (m *mount) close() error { return m.server.Unmount() }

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
