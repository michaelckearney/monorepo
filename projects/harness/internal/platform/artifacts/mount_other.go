//go:build !linux

package artifacts

type mount struct{}

func tryMount(*View) (*mount, error) { return nil, nil }
func (*mount) close() error          { return nil }
func (*mount) add(File)              {}
