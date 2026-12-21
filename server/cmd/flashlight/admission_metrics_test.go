package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

// Hold a real stream open while a second watch competes for the same slot.
// Unary calls still have an independent pool.
type metricProbe struct {
	connect.UnaryInterceptorFunc
	release chan struct{}
}

func (p *metricProbe) WrapStreamingHandler(connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, stream connect.StreamingHandlerConn) error {
		if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
			return err
		}
		select {
		case <-p.release:
			return context.Canceled
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func TestMetricContract(t *testing.T) {
	values, app, _ := testServingCredentials(t)
	values["FLASHLIGHT_HTTP_MAX_IN_FLIGHT"] = "1"
	settings, err := config.LoadServer(testEnv(values))
	if err != nil {
		t.Fatal(err)
	}

	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		t.Fatal(err)
	}

	spaces, closeStore, err := testOpener(t, func() {})(settings)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore()
	auth := server.Access()
	runtime, err := direct.Open(t.Context(), direct.Config{Namespaces: spaces, Callers: auth.Callers(), Limits: direct.Limits{MaxInFlight: settings.HTTP.MaxInFlight}})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	probe := &metricProbe{release: make(chan struct{}), UnaryInterceptorFunc: func(connect.UnaryFunc) connect.UnaryFunc {
		return func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
			return nil, context.DeadlineExceeded
		}
	}}
	release := sync.OnceFunc(func() { close(probe.release) })
	path, handler := runtime.Handler(httpserver.Caller, probe)
	mux := server.Handler(httpserver.Routes{DocumentPath: path, DocumentHandler: auth.ProtectDocument(handler), MetricsHandler: auth.ProtectMetrics(runtime.Metrics())})
	scrape := func(want ...string) {
		t.Helper()
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.TLS = verifiedPeer(t, testMetricsClientURI)
		mux.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("scrape: %d", res.Code)
		}
		assertMetricContract(t, res.Body.Bytes())
		lines := strings.Split(res.Body.String(), "\n")
		for _, sample := range want {
			if !slices.Contains(lines, sample) {
				t.Errorf("missing sample %s", sample)
			}
		}
	}

	s := httptest.NewUnstartedServer(mux)
	cert, err := tls.LoadX509KeyPair(settings.HTTP.TLSCertFile, settings.HTTP.TLSKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(readTLSFile(t, settings.HTTP.ClientCAFile)) {
		t.Fatal("could not load test CA")
	}
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots, Certificates: []tls.Certificate{cert}}
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	defer release()
	app.Timeout = 5 * time.Second
	client := pbconnect.NewDocumentServiceClient(app, s.URL)
	stream, err := client.WatchChanges(t.Context(), connect.NewRequest(&pb.WatchChangesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Receive() {
		t.Fatalf("stream: %v", stream.Err())
	}

	second, err := client.WatchChanges(t.Context(), connect.NewRequest(&pb.WatchChangesRequest{}))
	if err == nil {
		defer second.Close()
		if second.Receive() {
			t.Fatal("second watch admitted into full pool")
		}
		err = second.Err()
	}
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("second watch: %v", err)
	}
	if _, err := client.Get(t.Context(), connect.NewRequest(&pb.GetRequest{})); err == nil {
		t.Fatal("expected failed Get")
	}
	// Reject an oversized request based on its declared length before decoding.
	req := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceGetProcedure, nil)
	req.TLS = verifiedPeer(t, testDocumentClientURI)
	req.ContentLength = direct.MaxMessageBytes + (1 << 20)
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("body_limit: %d", res.Code)
	}

	scrape(
		`flashlight_rpc_admission_capacity{pool="unary"} 1`,
		`flashlight_rpc_admission_capacity{pool="watch"} 1`,
		`flashlight_rpc_admission_in_flight{pool="unary"} 0`,
		`flashlight_rpc_admission_in_flight{pool="watch"} 1`,
		`flashlight_rpc_admission_rejections_total{pool="watch",reason="overloaded"} 1`,
		`flashlight_rpc_admission_rejections_total{pool="unary",reason="overloaded"} 0`,
		`flashlight_rpc_admission_rejections_total{pool="unary",reason="body_limit"} 1`,
		`flashlight_rpc_in_flight{method="WatchChanges"} 1`,
		`flashlight_rpc_duration_seconds_count{method="WatchChanges"} 0`,
		`flashlight_rpc_duration_seconds_count{method="Get"} 1`,
		`flashlight_rpc_requests_total{code="deadline_exceeded",method="Get"} 1`,
	)
	release()
	if stream.Receive() || stream.Err() == nil {
		t.Fatal("expected canceled stream")
	}
	scrape(
		`flashlight_rpc_admission_in_flight{pool="watch"} 0`,
		`flashlight_rpc_in_flight{method="WatchChanges"} 0`,
		`flashlight_rpc_duration_seconds_count{method="WatchChanges"} 1`,
		`flashlight_rpc_requests_total{code="canceled",method="WatchChanges"} 1`,
	)
}
