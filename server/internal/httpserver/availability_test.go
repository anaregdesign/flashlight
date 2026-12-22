package httpserver

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestShutdownDrainsAdmittedRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var draining atomic.Bool
	entered, release, shuttingDown := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /apply", func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Handler: mux}
	defer server.Close()
	server.RegisterOnShutdown(func() { close(shuttingDown) })
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stopping, stop := context.WithCancel(ctx)
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		stopped <- runHTTP(stopping, server, func() error { return server.Serve(listener) }, time.Second, func() { draining.Store(true) })
	}()
	// Keep the drain assertion about the admitted request. A speculative idle
	// dial on the shared transport can leave an unrelated StateNew connection
	// in the server until well past the one-second test shutdown deadline.
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{MaxConnsPerHost: 1}}
	defer client.CloseIdleConnections()
	url := "http://" + listener.Addr().String()
	result := make(chan error, 1)
	go func() {
		response, err := client.Post(url+"/apply", "application/json", nil)
		if err == nil {
			response.Body.Close()
			if response.StatusCode != http.StatusNoContent {
				err = fmt.Errorf("admitted request status = %d", response.StatusCode)
			}
		}
		result <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("request never reached the Server")
	}
	stop()
	select {
	case <-shuttingDown:
	case <-ctx.Done():
		t.Fatal("cancellation did not trigger Server shutdown")
	}
	if !draining.Load() {
		t.Fatal("Server did not drain before shutdown")
	}
	select {
	case err := <-stopped:
		t.Fatalf("server exited before active request completed: %v", err)
	default:
	}
	unblock()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("supervisor exit = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("server did not exit after draining")
	}
}
