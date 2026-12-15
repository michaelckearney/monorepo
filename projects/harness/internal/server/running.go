package server

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

// Running is a harness started in a folder with a harness.yaml, serving
// its own routes on its port, as harness start runs it on a host, and the
// desktop app on your computer.
type Running struct {
	*Server
	stop context.CancelFunc
	http *http.Server
	done chan struct{}
}

// Start starts the harness for the harness.yaml in dir, keeping its data
// in db: the control plane, and its routes, for the containers, on its port.
func Start(ctx context.Context, dir string, db *sql.DB) (*Running, error) {
	ctx, stop := context.WithCancel(ctx)
	s, err := New(ctx, dir, db)
	if err != nil {
		stop()
		return nil, err
	}
	lns, err := s.Listen()
	if err != nil {
		s.closeBuiltin()
		stop()
		return nil, err
	}
	mux := http.NewServeMux()
	s.Routes(mux)
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	for _, ln := range lns {
		go hs.Serve(ln)
	}
	r := &Running{Server: s, stop: stop, http: hs, done: make(chan struct{})}
	go func() {
		s.Run(ctx)
		close(r.done)
	}()
	return r, nil
}

// Stop stops the harness, as a host stopping it would, and waits for it:
// its sessions stop, and are queued again on its next start.
func (r *Running) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r.http.Shutdown(ctx)
	r.stop()
	<-r.done
}
