package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestServeReleasesDirectoryOnBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	dir := filepath.Join(t.TempDir(), "db")
	if err := run(t.Context(), []string{"-data", dir, "-listen", listener.Addr().String()}); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("serve with occupied listener = %v, want address in use", err)
	}
	assertDirectoryReleased(t, dir)
}

func TestServeAssembledApplicationAndGracefulShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()

	dir := filepath.Join(t.TempDir(), "db")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, []string{"-data", dir, "-listen", address}, func(string, string) (net.Listener, error) {
			return listener, nil
		})
	}()
	stop := sync.OnceValue(func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(12 * time.Second):
			return errors.New("server did not shut down")
		}
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("server shutdown: %v", err)
		}
	})

	deadline, endProbe := context.WithTimeout(ctx, 5*time.Second)
	defer endProbe()
	httpClient := &http.Client{Timeout: 500 * time.Millisecond}
	defer httpClient.CloseIdleConnections()
	baseURL := "http://" + address
	client := flashlightv1connect.NewDocumentServiceClient(httpClient, baseURL)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := client.Get(deadline, connect.NewRequest(&flashlightv1.GetRequest{
			Key: &flashlightv1.DocumentKey{Collection: "probe", Id: "ready"},
		}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			break
		}
		select {
		case <-deadline.Done():
			t.Fatalf("server did not become ready: %v", err)
		case <-ticker.C:
		}
	}

	request, err := http.NewRequestWithContext(deadline, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `flashlight_storage_fenced 0`) {
		t.Fatalf("assembled metrics endpoint returned HTTP %d without healthy storage gauge", response.StatusCode)
	}

	if err := stop(); err != nil {
		t.Fatal(err)
	}
	assertDirectoryReleased(t, dir)
}

func assertDirectoryReleased(t *testing.T, dir string) {
	t.Helper()
	store, err := tarpstore.Open(t.Context(), dir)
	if err != nil {
		t.Fatalf("reopen directory after server shutdown: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}
