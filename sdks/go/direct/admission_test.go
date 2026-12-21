package direct_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
)

func admittedRuntime(t *testing.T, limits direct.Limits) *direct.Runtime {
	t.Helper()
	rt, err := direct.Open(t.Context(), direct.Config{Namespaces: []hitchstore.Keyspace{initialized(t)}, Callers: map[string]string{"app": "audit"}, Limits: limits})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	return rt
}

func app(context.Context) string { return "app" }

func TestDocumentAdmissionRejectsBeforeDecoding(t *testing.T) {
	rt := admittedRuntime(t, direct.Limits{MaxInFlight: 1})
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	_, handler := rt.Handler(app, connect.UnaryInterceptorFunc(func(connect.UnaryFunc) connect.UnaryFunc {
		return func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
			close(entered)
			<-release
			return connect.NewResponse(&pb.GetResponse{}), nil
		}
	}))
	active := make(chan int, 1)
	go func() {
		response := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceGetProcedure, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(response, req)
		active <- response.Code
	}()
	// New mounts must share the same capacity.
	_, another := rt.Handler(app)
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
		{name: "oversized body", length: direct.MaxMessageBytes + (64 << 10) + 1, status: http.StatusTooManyRequests, code: "resource_exhausted"},
		{name: "draining", drain: true, status: http.StatusServiceUnavailable, code: "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.drain {
				rt.Drain()
			}
			request := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceGetProcedure, strings.NewReader("{"))
			request.Header.Set("Content-Type", "application/json")
			request.ContentLength = tc.length
			response := httptest.NewRecorder()
			another.ServeHTTP(response, request)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.code) {
				t.Fatalf("admission returned HTTP %d and %q", response.Code, response.Body.String())
			}
		})
	}
	unblock()
	if result := <-active; result != http.StatusOK {
		t.Fatalf("admitted request status = %d", result)
	}
	metrics := httptest.NewRecorder()
	rt.Metrics().ServeHTTP(metrics, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, reason := range []string{"body_limit", "draining", "overloaded"} {
		if !strings.Contains(metrics.Body.String(), `flashlight_rpc_admission_rejections_total{pool="unary",reason="`+reason+`"} 1`) {
			t.Errorf("missing rejection %s", reason)
		}
	}
	if !strings.Contains(metrics.Body.String(), `flashlight_rpc_duration_seconds_count{method="Get"} 1`) {
		t.Fatal("completed call count must exclude rejections")
	}
}
