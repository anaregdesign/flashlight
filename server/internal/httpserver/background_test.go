package httpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/operations"
)

func backgroundListener(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestBackgroundMetricsOnly(t *testing.T) {
	l := backgroundListener(t)
	m := operations.New()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := ServeBackground(ctx, l, m.Handler(), func(job context.Context) error {
		m.Attempt()
		for _, request := range []struct {
			method, path string
			status       int
		}{
			{"GET", "/metrics", http.StatusOK},
			{"GET", "/readyz", http.StatusNotFound},
			{"GET", "/livez", http.StatusNotFound},
			{"POST", "/metrics", http.StatusMethodNotAllowed},
		} {
			req, err := http.NewRequestWithContext(job, request.method, "http://"+l.Addr().String()+request.path, nil)
			if err != nil {
				return err
			}
			res, err := client.Do(req)
			if err != nil {
				return err
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				return err
			}
			if res.StatusCode != request.status {
				return fmt.Errorf("%s %s returned %s", request.method, request.path, res.Status)
			}
			if request.status == http.StatusOK && !strings.Contains(string(body), "flashlight_projection_attempts_total 1\n") {
				return errors.New("missing reconciliation counter")
			}
		}
		cancel()
		if !errors.Is(job.Err(), context.Canceled) {
			return errors.New("parent cancellation did not reach worker")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("listener still open after shutdown: %v", err)
	}
}

func TestBackgroundListenerFailurePreservesWorkerOutcome(t *testing.T) {
	l := backgroundListener(t)
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	err := ServeBackground(ctx, l, http.NotFoundHandler(), func(job context.Context) error {
		// Force Accept to fail while the worker has an Apply in flight.
		if err := l.Close(); err != nil {
			return err
		}
		<-job.Done()
		if !errors.Is(job.Err(), context.Canceled) || ctx.Err() != nil {
			return errors.New("listener failure did not cancel the worker")
		}
		return document.ErrUnknownCommit
	})
	if !errors.Is(err, net.ErrClosed) || !errors.Is(err, document.ErrUnknownCommit) {
		t.Fatalf("lost listener failure or worker outcome: %v", err)
	}
}
