package desktop

import (
	"context"
	"github.com/michaelckearney/monorepo/framework/internal/managed"
	"github.com/michaelckearney/monorepo/framework/internal/server"
)

// Host describes an app's headless startup and settings. The desktop shell
// uses its own bundled copy when provisioning over SSH.
type Host = managed.App
type HostField = managed.Field

func RegisterHost(h Host) { managed.Application = h }

// OnUpgrade registers the app's work that must finish before an upgrade.
func OnUpgrade(drain func(), idle func() bool) {
	server.Drain, server.Idle = drain, idle
}

// ServeHost starts a control plane that supplies its own listeners.
func ServeHost(ctx context.Context) (bool, error) {
	if managed.Application.Serve == nil {
		return false, nil
	}
	return true, managed.Application.Serve(ctx)
}
