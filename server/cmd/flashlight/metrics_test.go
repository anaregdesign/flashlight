package main

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
)

// The mux sees the state supplied by the TLS listener. Full handshakes are
// exercised in TestMutualTLSRolesAndCertificateReplacement and TestMetricContract.
func verifiedPeer(t *testing.T, uri string) *tls.ConnectionState {
	t.Helper()
	return &tls.ConnectionState{Version: tls.VersionTLS13, VerifiedChains: [][]*x509.Certificate{{{URIs: []*url.URL{testClientURI(t, uri)}}}}}
}

func testServerHandler(t *testing.T, space hitchstore.Keyspace, telemetry *metrics.Metrics) http.Handler {
	t.Helper()
	values, _, _ := testServingCredentials(t)
	settings, err := config.LoadServer(testEnv(values))
	if err != nil {
		t.Fatal(err)
	}
	settings.HTTP.MaxMessageBytes = direct.MaxMessageBytes
	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := direct.Open(t.Context(), direct.Config{Databases: []hitchstore.Keyspace{space}, Callers: server.Callers(), Observer: telemetry})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return server.Handler(serverRoutes(runtime, telemetry))
}

func TestMetricsExposeRPCAndHitchActivity(t *testing.T) {
	telemetry := metrics.New()
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, []document.IndexDefinition{{
		Collection: "private-collection",
		Name:       "by_status",
		Fields:     []document.IndexField{{Path: []string{"status"}, Type: document.StringField}},
	}}, nil); err != nil {
		t.Fatal(err)
	}
	mux := testServerHandler(t, space, telemetry)

	request := func(method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.TLS = verifiedPeer(t, testMetricsClientURI)
		if method == http.MethodPost {
			req.TLS = verifiedPeer(t, testDocumentClientURI)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, res.Code, status, res.Body)
		}
		return res.Body.String()
	}

	body := `{"database":"test","batch":[{"key":{"collection":"private-collection","id":"private-id"},"put":{"body":{"fields":{"status":{"stringValue":"open"}}}},"currentDocument":{"exists":false}}]}`
	request(http.MethodPost, pbconnect.DocumentServiceApplyProcedure, body, http.StatusOK)
	request(http.MethodPost, pbconnect.DocumentServiceApplyProcedure, body, http.StatusConflict)
	request(http.MethodPost, pbconnect.DocumentServiceListProcedure, `{"database":"test","collection":"private-collection"}`, http.StatusOK)
	request(http.MethodPost, pbconnect.DocumentServiceGetProcedure, `{"database":"test","key":{"collection":"private-collection","id":"missing"}}`, http.StatusNotFound)
	request(http.MethodPost, pbconnect.DocumentServiceBatchGetProcedure, `{"database":"test","keys":[
		{"collection":"private-collection","id":"private-id"},
		{"collection":"private-collection","id":"missing"},
		{"collection":"private-collection","id":"missing"},
		{"collection":"private-collection","id":"private-id"}
	]}`, http.StatusOK)
	request(http.MethodPost, pbconnect.DocumentServiceBatchGetProcedure, `{"database":"test","keys":[{"id":"private-id"}]}`, http.StatusBadRequest)
	request(http.MethodPost, pbconnect.DocumentServiceGetProcedure, `{broken`, http.StatusBadRequest)
	request(http.MethodPost, "/"+pbconnect.DocumentServiceName+"/private-method", `{}`, http.StatusNotFound)

	for range 2 {
		scrape := request(http.MethodGet, "/metrics", "", http.StatusOK)
		assertMetricContract(t, []byte(scrape))
		if strings.Contains(scrape, "private-collection") || strings.Contains(scrape, "private-id") || strings.Contains(scrape, "private-method") {
			t.Error("scrape contained a collection, document ID, or unknown method")
		}
		lines := strings.Split(scrape, "\n")
		for _, want := range []string{
			`flashlight_rpc_requests_total{code="ok",method="Apply"} 1`,
			`flashlight_rpc_requests_total{code="already_exists",method="Apply"} 1`,
			`flashlight_rpc_requests_total{code="not_found",method="Get"} 1`,
			`flashlight_rpc_duration_seconds_count{method="Apply"} 2`,
			`flashlight_rpc_in_flight{method="Apply"} 0`,
			`flashlight_rpc_duration_seconds_count{method="Get"} 1`,
			`flashlight_http_document_duration_seconds_count{method="Get"} 2`,
			`flashlight_http_document_in_flight{method="Apply"} 0`,
			`flashlight_batch_get_keys_total{kind="requested"} 4`,
			`flashlight_batch_get_keys_total{kind="duplicate"} 2`,
			`flashlight_batch_get_keys_total{kind="found"} 2`,
			`flashlight_batch_get_keys_total{kind="missing"} 2`,
			"flashlight_apply_batch_operations_sum 2",
			"flashlight_list_documents_returned_sum 1",
			"flashlight_storage_commit_duration_seconds_count 1",
			`flashlight_storage_commit_outcomes_total{outcome="committed"} 1`,
			`flashlight_storage_commit_outcomes_total{outcome="unknown"} 0`,
			"flashlight_hitch_keyspace_ready 1",
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("scrape missing %q", want)
			}
		}
	}

	request(http.MethodPost, pbconnect.DocumentServiceQueryProcedure, `{"database":"test","collection":"private-collection","index":"by_status","equalPrefix":[{"stringValue":"open"}]}`, http.StatusOK)
	scrape := strings.Split(request(http.MethodGet, "/metrics", "", http.StatusOK), "\n")
	for _, want := range []string{
		"flashlight_query_documents_returned_sum 1",
	} {
		if !slices.Contains(scrape, want) {
			t.Errorf("scrape missing %q", want)
		}
	}
	var queriedBytes float64
	for _, line := range scrape {
		if sample, ok := strings.CutPrefix(line, "flashlight_query_document_bytes_read_total "); ok {
			queriedBytes, _ = strconv.ParseFloat(sample, 64)
			break
		}
	}
	if queriedBytes <= 0 {
		t.Errorf("scrape showed %v Query document bytes, want positive", queriedBytes)
	}
}

func TestManifestGaugeRequiresAllDatabases(t *testing.T) {
	m := metrics.New()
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
