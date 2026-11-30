package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func testServerHandler(t *testing.T, store *tarpstore.Store, telemetry *metrics.Metrics) http.Handler {
	t.Helper()
	settings, err := config.LoadServer(dbTestEnv("unused"))
	if err != nil {
		t.Fatal(err)
	}
	settings.HTTP.MaxMessageBytes = connectapi.MaxMessageBytes
	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler(serverRoutes(store, telemetry))
}

func TestMetricsExposeRPCAndTarpActivity(t *testing.T) {
	telemetry := metrics.New()
	dir := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, dir)
	store, err := (tarpstore.Options{}).OpenExistingWithObserver(t.Context(), dir, telemetry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	mux := testServerHandler(t, store, telemetry)

	request := func(method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == http.MethodPost {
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

	body := `{"batch":[{"key":{"collection":"private-collection","id":"private-id"},"put":{"body":{"fields":{"status":{"stringValue":"open"}}}},"currentDocument":{"exists":false}}]}`
	request(http.MethodPost, flashlightv1connect.DocumentServiceApplyProcedure, body, http.StatusOK)
	request(http.MethodPost, flashlightv1connect.DocumentServiceApplyProcedure, body, http.StatusConflict)
	request(http.MethodPost, flashlightv1connect.DocumentServiceListProcedure, `{"collection":"private-collection"}`, http.StatusOK)
	request(http.MethodPost, flashlightv1connect.DocumentServiceGetProcedure, `{"key":{"collection":"private-collection","id":"missing"}}`, http.StatusNotFound)
	request(http.MethodPost, flashlightv1connect.DocumentServiceBatchGetProcedure, `{"keys":[
		{"collection":"private-collection","id":"private-id"},
		{"collection":"private-collection","id":"missing"},
		{"collection":"private-collection","id":"missing"},
		{"collection":"private-collection","id":"private-id"}
	]}`, http.StatusOK)
	request(http.MethodPost, flashlightv1connect.DocumentServiceBatchGetProcedure, `{"keys":[{"id":"private-id"}]}`, http.StatusBadRequest)
	request(http.MethodPost, flashlightv1connect.DocumentServiceGetProcedure, `{broken`, http.StatusBadRequest)
	request(http.MethodPost, "/"+flashlightv1connect.DocumentServiceName+"/private-method", `{}`, http.StatusNotFound)

	for range 2 {
		scrape := request(http.MethodGet, "/metrics", "", http.StatusOK)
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
			`flashlight_storage_read_work_total{operation="BatchGet"} 2`,
			"flashlight_apply_batch_operations_sum 2",
			"flashlight_list_documents_returned_sum 1",
			"flashlight_storage_apply_lock_wait_seconds_count 2",
			"flashlight_storage_commit_duration_seconds_count 1",
			"flashlight_storage_commit_requests_sum 1",
			`flashlight_storage_apply_group_stops_total{reason="queue_empty"} 2`,
			`flashlight_storage_phase_duration_seconds_count{operation="Apply",phase="previous_document_read"} 2`,
			`flashlight_storage_phase_duration_seconds_count{operation="Apply",phase="index_changes"} 2`,
			`flashlight_storage_phase_duration_seconds_count{operation="Apply",phase="record_encode"} 2`,
			`flashlight_storage_phase_duration_seconds_count{operation="Apply",phase="pack_commit"} 1`,
			`flashlight_storage_commit_outcomes_total{outcome="committed"} 1`,
			`flashlight_storage_commit_outcomes_total{outcome="unknown"} 0`,
			"tarp_live_keys 2",
			"tarp_apply_commits_total 1",
			`tarp_commit_phase_duration_seconds_count{outcome="committed",path="append",phase="data_sync"} 1`,
			"tarp_applied_records_total 2",
			"tarp_compaction_last_error 0",
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("scrape missing %q", want)
			}
		}
	}

	if err := store.CreateIndex(t.Context(), document.IndexDefinition{
		Collection: "private-collection",
		Name:       "by_status",
		Fields:     []document.IndexField{{Path: []string{"status"}, Type: document.StringField}},
	}); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, flashlightv1connect.DocumentServiceQueryProcedure, `{"collection":"private-collection","index":"by_status","equalPrefix":[{"stringValue":"open"}]}`, http.StatusOK)
	scrape := strings.Split(request(http.MethodGet, "/metrics", "", http.StatusOK), "\n")
	for _, want := range []string{
		"flashlight_query_documents_returned_sum 1",
		`flashlight_storage_phase_duration_seconds_count{operation="Query",phase="value_fetch"} 1`,
		`flashlight_storage_phase_duration_seconds_count{operation="Query",phase="document_decode"} 1`,
		`flashlight_storage_phase_duration_seconds_count{operation="Query",phase="document_validate"} 1`,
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
