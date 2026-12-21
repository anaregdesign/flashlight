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
func ServeBackground(ctx context.Context, listener net.Listener, settings Config, handler http.Handler, run func(context.Context) error) error {
	grants, err := parseClientURIs(settings.MetricsClientURIs)
	if err != nil {
		return err
	}
	files, err := newTLSFiles(settings)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", (&Access{metrics: grants}).ProtectMetrics(handler))
	server := &http.Server{Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server.TLSConfig = files.configForServer(server)
	go files.watch(ctx)
	done := make(chan error, 1)
	go func() {
		err := server.ServeTLS(listener, "", "")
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
