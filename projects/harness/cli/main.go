// Command harness is the harness's client and CI tool. Inside a session's
// container it is the client bots call, with only their own bot's
// commands. In CI, harness ci runs the pipeline's steps. The server itself,
// harness serve, is the desktop app's binary: the runtime (see backend).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/michaelckearney/monorepo/projects/harness/internal/ci"
	"github.com/michaelckearney/monorepo/projects/harness/internal/client"
	"github.com/michaelckearney/monorepo/projects/harness/internal/platform/artifacts"
)

func main() {
	if tok := os.Getenv("HARNESS_TOKEN"); tok != "" {
		os.Exit(client.Run(os.Getenv("HARNESS_URL"), tok, os.Args[1:]))
	}
	if code, ok := artifacts.MountCommand(os.Args[1:]); ok {
		os.Exit(code)
	}
	if len(os.Args) > 1 && os.Args[1] == "ci" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		os.Exit(ci.Run(ctx, os.Args[2:]))
	}
	fmt.Fprintln(os.Stderr, "usage: harness ci ...\n\nIn a session's container, with HARNESS_TOKEN set, it is the harness client.")
	os.Exit(2)
}
