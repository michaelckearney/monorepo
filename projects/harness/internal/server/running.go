package server

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"time"
)

// Options supplies the host's UI and worker client. A plain control plane
// serves its own routes and can run without a desktop frontend.
type Options struct {
	Changed   func(...string)
	Authorize func(*http.Request) bool
	Prepare   func(context.Context, *Server) error
	Serve     func(context.Context, *Server, []net.Listener) error
}

// Running owns the control plane and its HTTP listeners.
type Running struct {
	*Server
	stop context.CancelFunc
	done chan struct{}
	err  error
}

func Start(ctx context.Context, dir string, db *sql.DB, opts Options) (*Running, error) {
	s, err := newServer(ctx, dir, db, opts)
	if err != nil {
		return nil, err
	}
	if opts.Prepare != nil {
		if err := opts.Prepare(ctx, s); err != nil {
			s.closeBuiltin()
			return nil, err
		}
	}
	listeners, err := s.Listen()
	if err != nil {
		s.closeBuiltin()
		return nil, err
	}
	serve := opts.Serve
	if serve == nil {
		serve = serveRoutes
	}
	ctx, stop := context.WithCancel(ctx)
	r := &Running{Server: s, stop: stop, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		defer stop()
		planeDone := make(chan struct{})
		go func() {
			defer close(planeDone)
			s.Run(ctx)
		}()
		r.err = serve(ctx, s, listeners)
		stop()
		for _, listener := range listeners {
			listener.Close()
		}
		<-planeDone
	}()
	return r, nil
}

func serveRoutes(ctx context.Context, s *Server, listeners []net.Listener) error {
	mux := http.NewServeMux()
	s.Routes(mux)
	httpServer := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, len(listeners))
	for _, listener := range listeners {
		go func() { errs <- httpServer.Serve(listener) }()
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if shutdownErr := httpServer.Shutdown(shutdown); shutdownErr != nil {
		httpServer.Close()
		if err == nil {
			err = shutdownErr
		}
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (r *Running) Wait() error {
	<-r.done
	return r.err
}

func (r *Running) Stop() {
	r.stop()
	r.Wait()
}
