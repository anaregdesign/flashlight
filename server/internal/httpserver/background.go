package httpserver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// ServeBackground exposes only process metrics to a local scraper.
// Failure to serve cancels the job. Its outcome, including an uncertain
// Apply during shutdown, is retained alongside any listener failure.
func ServeBackground(ctx context.Context, listener net.Listener, handler http.Handler, run func(context.Context) error) error {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", handler)
	server := &http.Server{Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
		cancel()
	}()
	result := run(ctx)
	stop := server.Close()
	return errors.Join(result, stop, <-done)
}
