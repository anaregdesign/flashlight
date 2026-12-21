package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/documenttest"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	"github.com/anaregdesign/flashlight/server/hosting"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func hostingVectors(t *testing.T, kind string, want int) [][]string {
	t.Helper()
	data, err := os.ReadFile("testdata/hosting.tsv")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for line := range strings.Lines(string(data)) {
		cols := strings.Fields(line)
		if cols[0] == kind {
			rows = append(rows, cols[1:])
		}
	}
	if len(rows) != want {
		t.Fatalf("%s: expected %d rows, found %d", kind, want, len(rows))
	}
	return rows
}

func hostValues(ca string) map[string]string {
	return map[string]string{
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       ca,
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": fmt.Sprintf("[%q]", testDocumentClientURI),
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":  fmt.Sprintf("[%q]", testMetricsClientURI),
	}
}

func TestHostingConfiguration(t *testing.T) {
	for _, row := range hostingVectors(t, "config", 16) {
		vals := hostValues("client.pem")
		if row[0] != "missing" {
			vals["FLASHLIGHT_LISTEN_ADDR"] = map[string]string{"empty": "", "valid": ":8080", "invalid": "?"}[row[0]]
		}
		if row[1] != "missing" {
			vals["FLASHLIGHT_HTTP_MAX_IN_FLIGHT"] = map[string]string{"empty": "", "valid": "1", "invalid": "0"}[row[1]]
		}
		cfg, err := hosting.Load(testEnv(vals))
		if err != nil {
			if row[2] != "reject" {
				t.Fatal(row, err)
			}
			continue
		}
		product, _, _, _ := config.Unpack(cfg)
		if strconv.Itoa(product.HTTP.MaxInFlight) != row[2] || product.HTTP.RequestTimeout != 20*time.Second || product.HTTP.WriteTimeout != 30*time.Second || cfg.ClientCAFile() != "client.pem" {
			t.Fatalf("wrong host limits for %v", row)
		}
		keys := cfg.Keyspaces()
		keys[0] = "forged"
		if !slices.Equal(cfg.Keyspaces(), []string{"flashlight.test"}) {
			t.Fatal("mutable registry")
		}
	}
	for _, name := range []string{"TLS_CERT_FILE", "TLS_KEY_FILE", "HTTP_READ_TIMEOUT", "HTTP_READ_HEADER_TIMEOUT", "HTTP_MAX_HEADER_BYTES", "HTTP_IDLE_TIMEOUT", "HTTP_SHUTDOWN_TIMEOUT"} {
		vals := hostValues("client.pem")
		vals["FLASHLIGHT_"+name] = ""
		if _, err := hosting.Load(testEnv(vals)); err == nil || !strings.Contains(err.Error(), name) {
			t.Error("listener key", name, err)
		}
	}
	values := hostValues("client.pem")
	for _, name := range []string{"FLASHLIGHT_TLS_CLIENT_CA_FILE", "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS"} {
		bad := maps.Clone(values)
		delete(bad, name)
		if _, err := hosting.Load(testEnv(bad)); err == nil || !strings.Contains(err.Error(), name) {
			t.Error("missing", name, err)
		}
	}
	for _, mode := range []string{"direct", "gateway"} {
		for _, duplicate := range []bool{false, true} {
			env := testEnv(values)
			_, err := hosting.Load(func(key string) (string, bool) {
				switch key {
				case "FLASHLIGHT_HITCH_MODE":
					return mode, true
				case "FLASHLIGHT_HITCH_SEEDS":
					if mode == "gateway" && !duplicate {
						return "", false
					}
				case "FLASHLIGHT_HITCH_ENDPOINT":
					return "https://gateway:8443", mode == "gateway" || duplicate
				}
				return env(key)
			})
			if (err != nil) != duplicate {
				t.Fatal(mode, duplicate, err)
			}
		}
	}
}

func TestHostingTrust(t *testing.T) {
	cert, key, roots := writeLoopbackCertificate(t)
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := newTestClientCA(t, "spiffe://clients/ca")
	other := newTestClientCA(t, "spiffe://clients/ca") // same subject, different signer
	clientRoots := x509.NewCertPool()
	clientRoots.AddCert(ca.certificate)
	clientRoots.AddCert(other.certificate)
	vals := hostValues(writeClientCAFile(t, ca.pem))
	cfg, err := hosting.Load(testEnv(vals))
	if err != nil {
		t.Fatal(err)
	}
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, nil, nil); err != nil {
		t.Fatal(err)
	}
	var closed atomic.Int32
	cfg = config.WithNamespaces(cfg, func(config.Server) ([]hitchstore.Keyspace, func(), error) {
		return []hitchstore.Keyspace{space}, func() { closed.Add(1) }, nil
	})
	rt, err := hosting.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	mux := http.NewServeMux()
	mux.Handle(rt.Handler())
	mux.Handle("GET /metrics", rt.Metrics())
	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, ClientCAs: clientRoots, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert}
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	for i, row := range hostingVectors(t, "identity", 8) {
		signer := ca
		if row[0] == "false" {
			signer = other
		}
		ids := map[string][]string{"app": {testDocumentClientURI}, "metrics": {testMetricsClientURI}, "missing": nil, "duplicate": {testDocumentClientURI, testDocumentClientURI}}
		client := newMTLSHTTPClient(t, roots, signer.issueSANs(t, time.Now().Add(-time.Minute), time.Now().Add(time.Hour), ids[row[1]]...))
		api := pbconnect.NewDocumentServiceClient(client, server.URL)
		k := &pb.DocumentKey{Collection: "checks", Id: strconv.Itoa(i)}
		put := connect.NewRequest(&pb.ApplyRequest{Namespace: "test", Batch: []*pb.Operation{{Key: k, Change: &pb.Operation_Put{Put: &pb.Put{Body: documenttest.Object(`{"value":true}`)}}}}})
		put.Header().Set("X-Forwarded-Client-Cert", testDocumentClientURI)
		before := space.Attempts()
		_, err := api.Apply(t.Context(), put)
		got := "allowed"
		if err != nil {
			got = connect.CodeOf(err).String()
		}
		if got != row[2] || ((before == space.Attempts()) != (got != "allowed")) {
			t.Fatalf("%v Apply = %s, writes = %d", row, got, space.Attempts()-before)
		}
		if got == "allowed" {
			if _, err := api.Get(t.Context(), connect.NewRequest(&pb.GetRequest{Namespace: "test", Key: k})); err != nil {
				t.Fatal(err)
			}
			if _, err := api.AckChanges(t.Context(), connect.NewRequest(&pb.AckChangesRequest{Namespace: "test"})); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatal("unbound ACK", err)
			}
			stream, err := api.WatchChanges(t.Context(), connect.NewRequest(&pb.WatchChangesRequest{Namespace: "test"}))
			if err == nil {
				if stream.Receive() {
					t.Fatal("watch without group")
				}
				err = stream.Err()
				stream.Close()
			}
			if connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatal("unbound watch", err)
			}
		}
		res, err := client.Get(server.URL + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		want := map[string]int{"unauthenticated": 401, "permission_denied": 403, "allowed": 200}[row[3]]
		if err != nil || res.StatusCode != want || strings.Contains(string(body), "flashlight_") != (want == 200) || strings.Contains(string(body), "go_goroutines") {
			t.Fatal(row, res.Status, err)
		}
		if want == 200 {
			assertMetricContract(t, body)
		}
	}
	rt.Drain()
	if rt.Ready(t.Context()) {
		t.Fatal("ready during drain")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { rt.Close() })
	}
	wg.Wait()
	if closed.Load() != 1 {
		t.Fatal("storage close count", closed.Load())
	}
}

type traceProbe struct {
	connect.UnaryInterceptorFunc
	watchStarted, watchCanceled, watchReleased chan struct{}
}

func (p *traceProbe) WrapStreamingHandler(connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, _ connect.StreamingHandlerConn) error {
		close(p.watchStarted)
		<-ctx.Done()
		close(p.watchCanceled)
		<-p.watchReleased
		return ctx.Err()
	}
}

type traceWriter struct{ *httptest.ResponseRecorder }

func (traceWriter) SetWriteDeadline(time.Time) error { return nil }

func TestHostingTrace(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	spaces, release, err := testOpener(t, func() {})(config.Server{})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	rt, err := direct.Open(ctx, direct.Config{Namespaces: spaces, Callers: map[string]string{"app": "audit"}, Limits: direct.Limits{MaxInFlight: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	unaryStarted, finish := make(chan struct{}, 2), make(chan struct{}, 2)
	probe := &traceProbe{watchStarted: make(chan struct{}), watchCanceled: make(chan struct{}), watchReleased: make(chan struct{}),
		UnaryInterceptorFunc: func(connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
				unaryStarted <- struct{}{}
				select {
				case <-finish:
					return connect.NewResponse(&pb.GetResponse{}), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
		}}
	_, h := rt.Handler(func(context.Context) string { return "app" }, probe)
	await := func(ch chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	watchDone, unaryDone := make(chan struct{}, 1), make(chan struct{}, 2)
	for _, row := range hostingVectors(t, "step", 13) {
		event, want := row[0], row[1]
		switch event {
		case "watch", "unary":
			path, kind, payload := pbconnect.DocumentServiceGetProcedure, "application/json", "{}"
			started, done := unaryStarted, unaryDone
			if event == "watch" {
				path, kind, payload = pbconnect.DocumentServiceWatchChangesProcedure, "application/connect+proto", "\x00\x00\x00\x00\x00"
				started, done = probe.watchStarted, watchDone
			}
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(payload))
			req.Header.Set("Content-Type", kind)
			w := traceWriter{httptest.NewRecorder()}
			if want == "ok" {
				go func() { h.ServeHTTP(w, req); done <- struct{}{} }()
				await(started)
			} else {
				h.ServeHTTP(w, req)
				if !strings.Contains(w.Body.String(), want) {
					t.Fatalf("%s: want %q, got %s", event, want, w.Body.String())
				}
			}
		case "drain":
			rt.Drain()
			await(probe.watchCanceled)
		case "finishWatch":
			close(probe.watchReleased)
			await(watchDone)
		case "finishUnary":
			finish <- struct{}{}
			await(unaryDone)
		case "close":
			if err := rt.Close(); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal(event)
		}
		if strconv.FormatBool(rt.Ready(ctx)) != row[5] {
			t.Fatal("readiness", row)
		}
		w := httptest.NewRecorder()
		rt.Metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		lines := strings.Split(w.Body.String(), "\n")
		for i, pool := range []string{"unary", "watch"} {
			if !slices.Contains(lines, `flashlight_rpc_admission_in_flight{pool="`+pool+`"} `+row[i+2]) {
				t.Fatal("occupancy", row)
			}
		}
		total := 0
		for _, line := range lines {
			if strings.HasPrefix(line, "flashlight_rpc_duration_seconds_count{") {
				n, err := strconv.Atoi(strings.Fields(line)[1])
				if err != nil {
					t.Fatal(err)
				}
				total += n
			}
		}
		if strconv.Itoa(total) != row[4] {
			t.Fatal("completed", total, row)
		}
	}
}
