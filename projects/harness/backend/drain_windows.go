package backend

import (
	"context"

	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// drainOnSignal does nothing on Windows, where the launcher does not run.
func drainOnSignal(context.Context, *server.Server) {}
