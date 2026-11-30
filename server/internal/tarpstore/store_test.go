package tarpstore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/tarp"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func missingDocumentCondition() *document.Precondition {
	return &document.Precondition{Kind: document.ExistsCondition}
}

func matchingUpdateTime(updateTime document.UpdateTime) *document.Precondition {
	return &document.Precondition{Kind: document.UpdateTimeCondition, UpdateTime: updateTime}
}

func readDocumentBody(t testing.TB, doc *document.Document) *flashlightv1.MapValue {
	t.Helper()
	if doc == nil {
		t.Fatal("missing stored document")
	}
	return &flashlightv1.MapValue{Fields: doc.GetFields()}
}

func readDocumentTime(t testing.TB, timestamp *timestamppb.Timestamp) document.UpdateTime {
	t.Helper()
	value, err := document.ParseUpdateTime(timestamp)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func openTestStore(ctx context.Context, dir string, observer Observer) (*Store, error) {
	db, err := tarp.OpenContext(ctx, dir, Options{}.tarpOptions())
	if err != nil {
		return nil, err
	}
	return newStore(ctx, db, dir, observer)
}

func TestApplyOutcomesAndFence(t *testing.T) {
	cause := errors.New("private-storage-error")
	priorFailure := &tarp.OpError{Operation: "compact", Outcome: tarp.Unknown, Err: cause}
	unhealthy := errors.Join(tarp.ErrUnhealthy, priorFailure)
	for _, tc := range []struct {
		name    string
		result  error
		outcome string
		commit  bool
		fenced  bool
		unknown bool
	}{
		{name: "healthy not applied", result: &tarp.OpError{Outcome: tarp.NotApplied, Err: cause}, outcome: "not_applied"},
		{name: "unhealthy not applied", result: &tarp.OpError{Outcome: tarp.NotApplied, Err: unhealthy}, outcome: "not_applied", fenced: true},
		{name: "unhealthy before publication", result: unhealthy, outcome: "not_applied", fenced: true},
		{name: "unknown", result: &tarp.OpError{Outcome: tarp.Unknown, Err: cause}, outcome: "unknown", fenced: true, unknown: true},
		{name: "committed unhealthy", result: &tarp.OpError{Outcome: tarp.Committed, Err: unhealthy}, outcome: "committed", commit: true, fenced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telemetry := metrics.New()
			store, err := openTestStore(t.Context(), t.TempDir(), telemetry)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			var attempts atomic.Int32
			store.apply = func(batch *tarp.WriteBatch) error {
				if attempts.Add(1) > 1 {
					return store.db.Apply(batch)
				}
				if tc.commit {
					if err := store.db.Apply(batch); err != nil {
						t.Error(err)
						return err
					}
				}
				return tc.result
			}
			server := httptest.NewServer(testHandler(store, telemetry))
			t.Cleanup(server.Close)
			client := flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL)
			key := &flashlightv1.DocumentKey{Collection: "items", Id: "private-id"}
			request := connect.NewRequest(&flashlightv1.ApplyRequest{Batch: []*flashlightv1.Operation{putAbsent(key, `{"private-body":true}`)}})
			response, err := client.Apply(t.Context(), request)
			if tc.commit {
				if err != nil || response.Msg.GetUpdateTime().CheckValid() != nil {
					t.Fatalf("committed Apply returned %v, %v", response, err)
				}
			} else {
				requireUnavailable(t, err, tc.unknown)
				if strings.Contains(err.Error(), cause.Error()) {
					t.Fatal("RPC exposed the storage error")
				}
			}
			if store.Fenced() != tc.fenced {
				t.Fatalf("Fenced = %t, want %t", store.Fenced(), tc.fenced)
			}
			checkApplyMetrics(t, server, tc.outcome, tc.fenced)
			_, getErr := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
			list, listErr := client.List(t.Context(), connect.NewRequest(&flashlightv1.ListRequest{Collection: "items"}))
			_, applyErr := client.Apply(t.Context(), request)
			if tc.fenced {
				requireUnavailable(t, getErr, false)
				requireUnavailable(t, listErr, false)
				requireUnavailable(t, applyErr, false)
				if attempts.Load() != 1 {
					t.Fatal("fenced Apply reached Tarp")
				}
				return
			}
			if connect.CodeOf(getErr) != connect.CodeNotFound || listErr != nil || len(list.Msg.GetDocuments()) != 0 || applyErr != nil {
				t.Fatalf("healthy handle after rejected batch: Get error=%v, List=%v (%v), Apply error=%v", getErr, list, listErr, applyErr)
			}
		})
	}
}

func testHandler(store *Store, telemetry *metrics.Metrics) http.Handler {
	mux := http.NewServeMux()
	telemetry.RegisterTarp(store)
	path, handler := connectapi.NewHandler(document.NewService(store), telemetry.Interceptor())
	mux.Handle(path, handler)
	mux.Handle("GET /metrics", telemetry.Handler())
	return mux
}

func putAbsent(key *flashlightv1.DocumentKey, body string) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key:             key,
		CurrentDocument: &flashlightv1.Precondition{ConditionType: &flashlightv1.Precondition_Exists{Exists: false}},
		Change:          &flashlightv1.Operation_Put{Put: &flashlightv1.Put{Body: documenttest.Object(body)}},
	}
}

func requireUnavailable(t *testing.T, err error, unknown bool) {
	t.Helper()
	var rpcErr *connect.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code() != connect.CodeUnavailable {
		t.Fatalf("got %v, want unavailable", err)
	}
	if !unknown {
		if len(rpcErr.Details()) != 0 {
			t.Fatalf("got details %v, want none", rpcErr.Details())
		}
		return
	}
	if len(rpcErr.Details()) != 1 {
		t.Fatalf("got %d details, want one", len(rpcErr.Details()))
	}
	detail, err := rpcErr.Details()[0].Value()
	if _, ok := detail.(*flashlightv1.CommitOutcomeUnknown); !ok || err != nil {
		t.Fatalf("got detail %T, %v, want CommitOutcomeUnknown", detail, err)
	}
}

func checkApplyMetrics(t *testing.T, server *httptest.Server, outcome string, fenced bool) {
	t.Helper()
	body := scrapeMetrics(t, server)
	want := "0"
	if fenced {
		want = "1"
	}
	for _, line := range []string{
		"\nflashlight_storage_fenced " + want + "\n",
		"\nflashlight_storage_commit_outcomes_total{outcome=\"" + outcome + "\"} 1\n",
		"\nflashlight_storage_apply_records_total{kind=\"document\"} 1\n",
		"\nflashlight_storage_apply_records_total{kind=\"metadata\"} 1\n",
	} {
		if !strings.Contains(body, line) {
			t.Errorf("metrics missing %q", strings.TrimSpace(line))
		}
	}
	for _, private := range []string{"private-storage-error", "private-id", "private-body"} {
		if strings.Contains(body, private) {
			t.Errorf("metrics contained %q", private)
		}
	}
}

func scrapeMetrics(t *testing.T, server *httptest.Server) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("metrics scrape returned %s", response.Status)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
