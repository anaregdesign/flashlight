package httpserver

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testMessageBytes = 4 << 20
const testHTTPBodyBytes = testMessageBytes + httpFramingAllowance

func testAdmissionConfig() Config {
	return Config{MaxInFlight: 4, MaxMessageBytes: testMessageBytes, RequestTimeout: time.Second}
}

func TestDocumentAdmissionRejectsBeforeDecoding(t *testing.T) {
	rejections := make(map[string]int)
	observePool := func(name string, _ int, _ func() int) func(string) {
		return func(reason string) { rejections[name+"/"+reason]++ }
	}
	limits := testAdmissionConfig()
	limits.MaxInFlight = 1
	var draining atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	handler := limitRPCRequests(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}), observePool, limits, &draining)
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
		{name: "oversized body", length: testHTTPBodyBytes + 1, status: http.StatusTooManyRequests, code: "resource_exhausted"},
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
	for _, reason := range []string{"body_limit", "draining", "overloaded"} {
		if count := rejections["unary/"+reason]; count != 1 {
			t.Errorf("rejection count for %s = %d, want 1", reason, count)
		}
	}
}

func TestRequestLifetimeLimitAndStreamingBodyLimit(t *testing.T) {
	limits := testAdmissionConfig()
	limits.RequestTimeout = 45 * time.Millisecond
	var draining atomic.Bool
	observed := make(chan error, 1)
	handler := limitRPCRequests(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
		observed <- request.Context().Err()
	}), nil, limits, &draining)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if err := <-observed; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request context ended with %v", err)
	}

	handler = limitRPCRequests(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		read, err := io.Copy(io.Discard, request.Body)
		var limit *http.MaxBytesError
		if read != testHTTPBodyBytes || !errors.As(err, &limit) {
			t.Errorf("streamed %d bytes with %v, want transport limit", read, err)
		}
	}), nil, testAdmissionConfig(), &draining)
	request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, testHTTPBodyBytes+1)))
	request.ContentLength = -1
	handler.ServeHTTP(httptest.NewRecorder(), request)
}

func TestHTTP1OverloadReturnsWithoutWaitingForAnUnreadBody(t *testing.T) {
	limits := testAdmissionConfig()
	limits.MaxInFlight = 1
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	handler := limitRPCRequests(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}), nil, limits, &atomic.Bool{})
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

func TestUnreadyCanRecoverAndShutdownDrainsAdmittedRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var draining, storageUnready atomic.Bool
	entered, release, shuttingDown := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	ready := readiness(func(context.Context) bool { return !storageUnready.Load() }, &draining)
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
	stopping, stop := context.WithCancel(ctx)
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		stopped <- runHTTP(stopping, server, func() error { return server.Serve(listener) }, &draining, time.Second)
	}()
	// Keep the drain assertion about the admitted request. A speculative idle
	// dial on the shared transport can leave an unrelated StateNew connection
	// in the server until well past the one-second test shutdown deadline.
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{MaxConnsPerHost: 1}}
	defer client.CloseIdleConnections()
	url := "http://" + listener.Addr().String()
	for _, status := range []int{204, 503, 204} {
		storageUnready.Store(status == 503)
		response, err := client.Get(url + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if response.StatusCode != status {
			t.Fatalf("readiness = %d, want %d", response.StatusCode, status)
		}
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
	stop()
	select {
	case <-shuttingDown:
	case <-ctx.Done():
		t.Fatal("cancellation did not trigger Server shutdown")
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
		if err != nil {
			t.Fatalf("supervisor exit = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("server did not exit after draining")
	}
}

func TestProbeContract(t *testing.T) {
	probe := &url.URL{Scheme: "spiffe", Host: "apps", Path: "/probe"}
	server := &Server{config: testAdmissionConfig(), auth: &clientAuth{probe: map[string]struct{}{probe.String(): {}}}}
	var ready bool
	calls := 0
	routes := Routes{
		DocumentPath:    "/service/",
		DocumentHandler: http.NotFoundHandler(),
		Ready: func(context.Context) bool {
			calls++
			return ready
		},
	}
	handler := server.Handler(routes)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, tc := range []struct {
			storage, drain bool
			want           int
		}{
			{true, false, http.StatusNoContent},
			{false, false, http.StatusServiceUnavailable},
			{false, true, http.StatusServiceUnavailable},
			{true, true, http.StatusServiceUnavailable},
			{true, false, http.StatusNoContent},
		} {
			ready = tc.storage
			server.draining.Store(tc.drain)
			for _, path := range []string{"/livez", "/readyz"} {
				want, wantCalls := http.StatusNoContent, calls
				if path == "/readyz" {
					want = tc.want
					if !tc.drain {
						wantCalls++
					}
				}
				w := httptest.NewRecorder()
				req := httptest.NewRequest(method, path, nil)
				req.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{{URIs: []*url.URL{probe}}}}}
				handler.ServeHTTP(w, req)
				if w.Code != want || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" || calls != wantCalls {
					t.Fatalf("%s %s (storage=%t, drain=%t): got %d, body %q, cache %q, reads %d. Want %d and %d reads", method, path, ready, tc.drain, w.Code, w.Body, w.Header().Get("Cache-Control"), calls, want, wantCalls)
				}
			}
		}
	}
	// Both methods honor the same certificate roles before a readiness check.

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{"/livez", "/readyz"} {
			before := calls
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			if w.Code != http.StatusUnauthorized || calls != before {
				t.Fatalf("unauthorized %s %s returned %d with %d manifest checks", method, path, w.Code, calls-before)
			}
		}
	}
}
