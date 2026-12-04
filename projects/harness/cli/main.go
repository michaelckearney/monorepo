// Command harness is the harness. On the host, harness start runs the
// server. Inside a session's container it is the client bots call, with
// only their own bot's commands.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/michaelckearney/monorepo/projects/harness/internal/client"
	"github.com/michaelckearney/monorepo/projects/harness/internal/server"
)

func main() {
	if tok := os.Getenv("HARNESS_TOKEN"); tok != "" {
		os.Exit(client.Run(os.Getenv("HARNESS_URL"), tok, os.Args[1:]))
	}
	if len(os.Args) != 2 || os.Args[1] != "start" {
		fmt.Fprintln(os.Stderr, "usage: harness start\n\nStarts the server for the repo in harness.yaml, read from this folder.")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, _ := os.Getwd()
	if err := server.Start(ctx, dir); err != nil {
		fmt.Fprintln(os.Stderr, "harness:", err)
		os.Exit(1)
	}
}
