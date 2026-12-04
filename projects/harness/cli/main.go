// Command harness is the harness's runtime, which the launcher (launcher/)
// runs on a host and keeps up to date. On the host, harness start runs the
// server. Inside a session's container it is the client bots call, with
// only their own bot's commands. In CI, harness ci runs the pipeline's
// steps.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/michaelckearney/monorepo/projects/harness/internal/ci"
	"github.com/michaelckearney/monorepo/projects/harness/internal/client"
	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

// version is the release, set when CI builds it.
var version = "dev"

func main() {
	if tok := os.Getenv("HARNESS_TOKEN"); tok != "" {
		os.Exit(client.Run(os.Getenv("HARNESS_URL"), tok, os.Args[1:]))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "ci" {
		os.Exit(ci.Run(ctx, os.Args[2:]))
	}
	if len(os.Args) != 2 || os.Args[1] != "start" {
		fmt.Fprintln(os.Stderr, "usage: harness start | harness ci ...\n\nharness start starts the server for the repo in harness.yaml, read from this folder.")
		os.Exit(2)
	}
	dir, _ := os.Getwd()
	fmt.Fprintln(os.Stderr, "harness: runtime", version)
	if err := server.Start(ctx, dir); err != nil {
		fmt.Fprintln(os.Stderr, "harness:", err)
		os.Exit(1)
	}
}
