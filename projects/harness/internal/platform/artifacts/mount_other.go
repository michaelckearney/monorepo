//go:build !linux

package artifacts

import (
	"context"

	"github.com/michaelckearney/monorepo/projects/harness/internal/workspace"
)

type mount struct{}

func tryMount(context.Context, *View, workspace.Runtime, string, string) (*mount, error) {
	return nil, nil
}
func detach(context.Context, workspace.Runtime, string, string) error { return nil }
func MountCommand([]string) (int, bool)                               { return 0, false }
func (*mount) close() error                                           { return nil }
func (*mount) add(File)                                               {}
