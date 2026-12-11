//go:build !windows

package backend

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// drainOnSignal drains s when the launcher sends SIGUSR1, which it does
// once a newer runtime is out: no new session starts, so the running ones
// end and it can switch.
func drainOnSignal(ctx context.Context, s *server.Server) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGUSR1)
	go func() {
		defer signal.Stop(c)
		select {
		case <-c:
			s.Drain()
		case <-ctx.Done():
		}
	}()
}
