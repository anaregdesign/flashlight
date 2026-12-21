package direct

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/metrics"
)

const testHTTPBodyBytes = MaxMessageBytes + httpFramingAllowance

func TestRequestLifetimeLimitAndStreamingBodyLimit(t *testing.T) {
	limits := Limits{MaxInFlight: 4, RequestTimeout: 45 * time.Millisecond, WriteTimeout: time.Second}

	observed := make(chan error, 1)
	handler := newAdmission(limits, metrics.New()).handler(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
		observed <- request.Context().Err()
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil))
	if err := <-observed; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request context ended with %v", err)
	}

	handler = newAdmission(limits, metrics.New()).handler(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		read, err := io.Copy(io.Discard, request.Body)
		var limit *http.MaxBytesError
		if read != testHTTPBodyBytes || !errors.As(err, &limit) {
			t.Errorf("streamed %d bytes with %v, want transport limit", read, err)
		}
	}))
	request := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, testHTTPBodyBytes+1)))
	request.ContentLength = -1
	handler.ServeHTTP(httptest.NewRecorder(), request)
}

func TestHTTP1OverloadReturnsWithoutWaitingForAnUnreadBody(t *testing.T) {
	limits := Limits{MaxInFlight: 4, RequestTimeout: time.Second, WriteTimeout: time.Second}
	limits.MaxInFlight = 1
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	handler := newAdmission(limits, metrics.New()).handler(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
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
