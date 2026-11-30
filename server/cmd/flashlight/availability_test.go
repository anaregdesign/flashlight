package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/metrics"
)

func TestDocumentAdmissionRejectsBeforeDecoding(t *testing.T) {
	telemetry := metrics.New()
	limits := defaultRequestLimits()
	limits.maxInFlight = 1
	var draining atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	handler := limitDocumentRequests(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}), telemetry, limits, &draining)
	active := make(chan int, 1)
	go func() {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/", nil))
		active <- response.Code
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("no request admitted")
	}

	for _, tc := range []struct {
		name   string
		length int64
		drain  bool
		status int
		code   string
	}{
		{name: "overloaded", status: http.StatusTooManyRequests, code: "resource_exhausted"},
		{name: "oversized body", length: maxHTTPBodyBytes + 1, status: http.StatusTooManyRequests, code: "resource_exhausted"},
		{name: "draining", drain: true, status: http.StatusServiceUnavailable, code: "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draining.Store(tc.drain)
			request := httptest.NewRequest(http.MethodPost, "/", nil)
			request.Header.Set("Content-Type", "application/json")
			request.ContentLength = tc.length
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.code) {
				t.Fatalf("admission returned HTTP %d and %q", response.Code, response.Body.String())
			}
		})
	}
	unblock()
	if result := <-active; result != http.StatusNoContent {
		t.Fatalf("admitted request status = %d", result)
	}
	response := httptest.NewRecorder()
	telemetry.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, reason := range []string{"body_limit", "draining", "overloaded"} {
		if sample := fmt.Sprintf(`flashlight_rpc_admission_rejections_total{reason=%q} 1`, reason); !strings.Contains(response.Body.String(), sample) {
			t.Errorf("missing rejection counter %s", sample)
		}
	}
}

func TestRequestLifetimeLimitAndStreamingBodyLimit(t *testing.T) {
	limits := defaultRequestLimits()
	limits.requestTimeout = 45 * time.Millisecond
	var draining atomic.Bool
	observed := make(chan error, 1)
	handler := limitDocumentRequests(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
		observed <- request.Context().Err()
	}), metrics.New(), limits, &draining)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if err := <-observed; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request context ended with %v", err)
	}

	handler = limitDocumentRequests(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		read, err := io.Copy(io.Discard, request.Body)
		var limit *http.MaxBytesError
		if read != maxHTTPBodyBytes || !errors.As(err, &limit) {
			t.Errorf("streamed %d bytes with %v, want transport limit", read, err)
		}
	}), metrics.New(), defaultRequestLimits(), &draining)
	request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, maxHTTPBodyBytes+1)))
	request.ContentLength = -1
	handler.ServeHTTP(httptest.NewRecorder(), request)
}

func TestHTTP1OverloadReturnsWithoutWaitingForAnUnreadBody(t *testing.T) {
	limits := defaultRequestLimits()
	limits.maxInFlight = 1
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	handler := limitDocumentRequests(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}), metrics.New(), limits, &atomic.Bool{})
	server := httptest.NewServer(handler)
	defer server.Close()
	defer unblock()
	result := make(chan error, 1)
	go func() {
		response, err := server.Client().Post(server.URL, "application/json", nil)
		if err == nil {
			response.Body.Close()
		}
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("no request admitted")
	}
	conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	_, err = io.WriteString(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 128\r\n\r\n{")
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read a rejection before uploading the rest of the body: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusTooManyRequests || !response.Close {
		t.Fatalf("overload response = %d, close = %v", response.StatusCode, response.Close)
	}
	unblock()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestFenceDrainsAdmittedRequestBeforeRestart(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var draining, storageFenced atomic.Bool
	fence := make(chan struct{})
	entered, release, shuttingDown := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	ready := readiness(storageFenced.Load, &draining)
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", ready)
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
	stopped := make(chan error, 1)
	go func() {
		stopped <- runHTTP(ctx, server, func() error { return server.Serve(listener) }, &draining, fence)
	}()
	client := &http.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	url := "http://" + listener.Addr().String()
	response, err := client.Get(url + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("initial readiness = %d", response.StatusCode)
	}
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
	storageFenced.Store(true)
	close(fence)
	select {
	case <-shuttingDown:
	case <-ctx.Done():
		t.Fatal("terminal fence did not trigger Server shutdown")
	}
	recorder := httptest.NewRecorder()
	ready.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if !draining.Load() || recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("readiness during drain = %d", recorder.Code)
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
		if !errors.Is(err, errStorageFenced) {
			t.Fatalf("supervisor exit = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("server did not exit after draining")
	}
}
