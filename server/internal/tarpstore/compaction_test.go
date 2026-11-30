package tarpstore

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/tarp"
)

func TestAutomaticCompactionWithConnectChurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	dir := filepath.Join(t.TempDir(), "db")
	options := Options{TargetSegmentBytes: 8 << 20}
	if err := options.Initialize(ctx, dir); err != nil {
		t.Fatal(err)
	}
	telemetry := metrics.New()
	store, err := options.OpenExistingWithObserver(ctx, dir, telemetry)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(testHandler(store, telemetry))
	stop := sync.OnceFunc(func() {
		server.Close()
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	client := flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL)
	apply := func(operations ...*flashlightv1.Operation) [][]byte {
		t.Helper()
		response, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{Operations: operations}))
		if err != nil {
			t.Fatal(err)
		}
		return response.Msg.GetRevisions()
	}

	const stableBody = ` {"number":9007199254740993,"state":"ready"} `
	stableKey := &flashlightv1.DocumentKey{Collection: "records", Id: "stable"}
	stableRevision := apply(putAbsent(stableKey, stableBody))[0]
	largeBody := `{"expires_at":"2026-12-01T00:00:00Z","state":"pending","payload":"` + strings.Repeat("p", 240<<10) + `"}`
	const perBatch = 8
	keys := make([]*flashlightv1.DocumentKey, 32)
	seedRevisions := make([][]byte, 0, len(keys))
	for start := 0; start < len(keys); start += perBatch {
		operations := make([]*flashlightv1.Operation, perBatch)
		for j := range operations {
			i := start + j
			keys[i] = &flashlightv1.DocumentKey{Collection: "jobs", Id: fmt.Sprintf("job-%02d", i)}
			operations[j] = putAbsent(keys[i], largeBody)
		}
		seedRevisions = append(seedRevisions, apply(operations...)...)
	}
	firstSegment := store.Stats()
	if firstSegment.SelectedSegments != 1 {
		t.Fatalf("selected segments before rotation = %d, want one", firstSegment.SelectedSegments)
	}
	// Hold the old segment across the cleaner's publication so retirement and
	// eventual unlink can be checked separately.
	snapshot, err := store.db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	rotation := make([]*flashlightv1.Operation, 4)
	for i := range rotation {
		rotation[i] = putAbsent(&flashlightv1.DocumentKey{Collection: "jobs", Id: fmt.Sprintf("next-%d", i)}, largeBody)
	}
	apply(rotation...)
	if stats := store.Stats(); stats.SelectedSegments != 2 {
		t.Fatalf("selected segments after rotation = %d, want two", stats.SelectedSegments)
	}

	const replacedBody = ` {"state":"completed","expires_at":"2026-12-01T00:00:00Z"} `
	updatedRevisions := make([][]byte, 0, len(keys)/2)
	for start := 0; start < len(keys); start += perBatch {
		operations := make([]*flashlightv1.Operation, perBatch)
		for j := range operations {
			i := start + j
			if i%2 == 0 {
				operations[j] = putIfRevision(keys[i], replacedBody, seedRevisions[i])
			} else {
				operations[j] = &flashlightv1.Operation{
					Key: keys[i],
					Change: &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{
						ExpectedRevision: seedRevisions[i],
					}},
				}
			}
		}
		updatedRevisions = append(updatedRevisions, apply(operations...)...)
		checkCompactionDocument(t, ctx, client, stableKey, stableBody, stableRevision)
	}
	waitForCleaner(t, ctx, store, func(stats tarp.Stats, activity tarp.AutoCompactionStatus) bool {
		checkCompactionDocument(t, ctx, client, stableKey, stableBody, stableRevision)
		_, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{
			putIfRevision(keys[0], replacedBody, seedRevisions[0]),
		}}))
		if connect.CodeOf(err) != connect.CodeAborted {
			t.Fatalf("stale Apply while cleaner runs = %v, want aborted", err)
		}
		return stats.SelectedDataBytes < firstSegment.SelectedDataBytes/2 && activity.PinnedRetiredDataBytes > 0
	})
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	waitForCleaner(t, ctx, store, func(_ tarp.Stats, activity tarp.AutoCompactionStatus) bool {
		return activity.PinnedRetiredDataBytes == 0 && activity.UnlinkedBytes >= firstSegment.SelectedDataBytes
	})
	scrape := scrapeMetrics(t, server)
	unlinked := compactionMetric(t, scrape, "tarp_compaction_unlinked_bytes_total")
	selected := compactionMetric(t, scrape, "tarp_selected_data_bytes")
	if unlinked < float64(firstSegment.SelectedDataBytes) || selected >= float64(firstSegment.SelectedDataBytes)/2 {
		t.Fatalf("expected reclaimed DATA, got unlinked=%f, selected=%f", unlinked, selected)
	}
	if got := compactionMetric(t, scrape, "tarp_compaction_last_error"); got != 0 {
		t.Fatalf("last compaction error metric = %f, want 0", got)
	}
	for i := range keys {
		if i%2 == 0 {
			checkCompactionDocument(t, ctx, client, keys[i], replacedBody, updatedRevisions[i/2])
		} else if _, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: keys[i]})); connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatalf("Get deleted job after reclamation = %v, want not found", err)
		}
	}
	// The revision copied by the cleaner must still admit a matching Put.
	const finalBody = `{"kind":"closed"}`
	finalRevision := apply(putIfRevision(stableKey, finalBody, stableRevision))[0]
	stop()

	reopened, err := options.OpenExistingWithObserver(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	}()
	reopenedServer := httptest.NewServer(testHandler(reopened, metrics.New()))
	defer reopenedServer.Close()
	client = flashlightv1connect.NewDocumentServiceClient(reopenedServer.Client(), reopenedServer.URL)
	checkCompactionDocument(t, ctx, client, stableKey, finalBody, finalRevision)
	for i := range keys {
		if i%2 == 0 {
			checkCompactionDocument(t, ctx, client, keys[i], replacedBody, updatedRevisions[i/2])
		} else if _, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: keys[i]})); connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatalf("Get deleted job after reopen = %v, want not found", err)
		}
	}
}

func compactionMetric(t *testing.T, scrape, name string) float64 {
	t.Helper()
	for line := range strings.Lines(scrape) {
		if text, ok := strings.CutPrefix(line, name+" "); ok {
			var value float64
			if _, err := fmt.Sscanf(text, "%f", &value); err != nil {
				t.Fatalf("invalid metric %q: %v", line, err)
			}
			return value
		}
	}
	t.Fatalf("metrics missing %q", name)
	return 0
}

func putIfRevision(key *flashlightv1.DocumentKey, body string, revision []byte) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key: key,
		Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{
			Condition: &flashlightv1.Put_ExpectedRevision{ExpectedRevision: revision},
			JsonBody:  []byte(body),
		}},
	}
}

func checkCompactionDocument(t *testing.T, ctx context.Context, client flashlightv1connect.DocumentServiceClient, key *flashlightv1.DocumentKey, body string, revision []byte) {
	t.Helper()
	response, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
	if err != nil {
		t.Fatal(err)
	}
	doc := response.Msg.GetDocument()
	if string(doc.GetJsonBody()) != body || !bytes.Equal(doc.GetRevision(), revision) {
		t.Fatalf("Get %v = %v, want body %q with revision %x", key, doc, body, revision)
	}
}

func waitForCleaner(t *testing.T, ctx context.Context, store *Store, ready func(tarp.Stats, tarp.AutoCompactionStatus) bool) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		stats, status := store.Stats(), store.AutoCompactionStatus()
		if ready(stats, status) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("automatic cleaner did not reach expected state: %v, stats=%+v, status=%+v", ctx.Err(), stats, status)
		case <-ticker.C:
		}
	}
}
