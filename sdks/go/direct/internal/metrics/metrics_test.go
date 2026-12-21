package metrics

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
)

func TestHandlerCode(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "ok"},
		{fmt.Errorf("wrapped: %w", context.Canceled), "canceled"},
		{fmt.Errorf("wrapped: %w", context.DeadlineExceeded), "deadline_exceeded"},
		{connect.NewError(connect.CodeAborted, context.DeadlineExceeded), "aborted"},
		{connect.NewError(connect.Code(777), context.Canceled), "unknown"},
		{fmt.Errorf("private details"), "unknown"},
	} {
		if got := handlerCode(tc.err); got != tc.want {
			t.Errorf("handlerCode(%v) = %s, want %s", tc.err, got, tc.want)
		}
	}
}

func TestManifestGaugeRequiresAllNamespaces(t *testing.T) {
	m := New()
	m.ObserveHitchReady("blog", false)
	m.ObserveHitchReady("sns", false)
	m.ObserveHitchReady("blog", true)
	check := func(want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if !strings.Contains(rec.Body.String(), "flashlight_hitch_keyspace_ready "+want+"\n") {
			t.Fatalf("expected aggregate manifest readiness %s", want)
		}
	}
	check("0")
	m.ObserveHitchReady("sns", true)
	check("1")
}
