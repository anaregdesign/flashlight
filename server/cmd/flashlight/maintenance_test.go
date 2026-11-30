package main

import (
	"errors"
	"io/fs"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func TestLiveBackupAndOfflineRestore(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	original := filepath.Join(root, "original")
	backup := filepath.Join(root, "backup")
	restored := filepath.Join(root, "restored")
	initTestDatabase(t, original)
	client, store, stop := startMaintenanceTestDB(t, original)
	audit := []byte(`{"event": "started"}`)
	payload := []byte(`{ "value": 9007199254740993 }`)
	result, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{
		Operations: []*flashlightv1.Operation{
			maintenancePut("records", "b", []byte(`{}`)),
			maintenancePut("records", "a", payload),
			maintenancePut("audit", "batch", audit),
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := store.Backup(ctx, backup); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("backup over existing destination = %v, want ErrExist", err)
	}
	// The batch wrote three documents and the database clock.
	if info, err := tarpstore.VerifyBackup(ctx, backup); err != nil || info.LastUserSequence != 4 || info.LiveKeys != 4 {
		t.Fatalf("verify backup = %+v, %v", info, err)
	}

	if _, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{
		Operations: []*flashlightv1.Operation{maintenancePut("records", "later", []byte(`{}`))},
	})); err != nil {
		t.Fatal(err)
	}
	stop()

	if err := (tarpstore.Options{}).Restore(ctx, backup, restored); err != nil {
		t.Fatal(err)
	}
	if err := (tarpstore.Options{}).Restore(ctx, backup, restored); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("restore over existing destination = %v, want ErrExist", err)
	}

	client, _, stop = startMaintenanceTestDB(t, restored)
	defer stop()
	page, err := client.List(ctx, connect.NewRequest(&flashlightv1.ListRequest{Collection: "records"}))
	if err != nil {
		t.Fatal(err)
	}
	docs := page.Msg.GetDocuments()
	if len(docs) != 2 || docs[0].GetKey().GetId() != "a" || docs[1].GetKey().GetId() != "b" || page.Msg.GetNextPageToken() != "" {
		t.Fatalf("restored records = %v", page.Msg)
	}
	if !proto.Equal(documenttest.Fields(docs[0]), documenttest.Object(string(payload))) ||
		docs[0].GetUpdateTime() == nil || !proto.Equal(docs[0].GetUpdateTime(), result.Msg.GetUpdateTimes()[1]) ||
		docs[1].GetUpdateTime() == nil || !proto.Equal(docs[1].GetUpdateTime(), result.Msg.GetUpdateTimes()[0]) ||
		!proto.Equal(docs[0].GetCreateTime(), docs[0].GetUpdateTime()) || !proto.Equal(docs[1].GetCreateTime(), docs[1].GetUpdateTime()) {
		t.Fatal("restored record body or timestamps changed")
	}
	event, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{
		Key: &flashlightv1.DocumentKey{Collection: "audit", Id: "batch"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(documenttest.Fields(event.Msg.GetDocument()), documenttest.Object(string(audit))) ||
		event.Msg.GetDocument().GetUpdateTime() == nil || !proto.Equal(event.Msg.GetDocument().GetUpdateTime(), result.Msg.GetUpdateTimes()[2]) {
		t.Fatal("the cross-collection operation changed during restore")
	}
}

func TestLiveCompactReclaimsActiveSegment(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, dir)
	client, store, _ := startMaintenanceTestDB(t, dir)
	initial := store.Stats()
	live := maintenancePut("records", "live", []byte(` { "value": 9007199254740993 } `))
	expired := maintenancePut("cache", "expired", []byte(`{"data":"`+strings.Repeat("x", 32<<10)+`"}`))
	put, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{
		Operations: []*flashlightv1.Operation{live, expired},
	}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{{
		Key: expired.GetKey(),
		Change: &flashlightv1.Operation_Delete{Delete: &flashlightv1.Delete{
			CurrentDocument: &flashlightv1.Precondition{ConditionType: &flashlightv1.Precondition_UpdateTime{UpdateTime: put.Msg.GetUpdateTimes()[1]}},
		}},
	}}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: expired.GetKey()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("Get deleted document immediately after Apply = %v", err)
	}
	before := store.Stats()
	if before.SelectedSegments != initial.SelectedSegments || before.TombstoneBytes == 0 || before.ObsoletePutBytes == 0 {
		t.Fatalf("wanted obsolete data in one active segment, got %+v", before)
	}
	compaction, err := store.Compact(ctx)
	if err != nil || compaction.UnlinkedBytes <= 0 || compaction.PinnedRetiredDataBytes != 0 {
		t.Fatalf("expected reclaim and no remaining pins, got %+v, %v", compaction, err)
	}
	after := store.Stats()
	if after.SelectedDataBytes >= before.SelectedDataBytes || after.ObsoletePutBytes != 0 || after.TombstoneBytes != 0 {
		t.Fatalf("compaction did not reclaim obsolete DATA: before=%+v, after=%+v", before, after)
	}
	got, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: live.GetKey()}))
	if err != nil || !proto.Equal(documenttest.Fields(got.Msg.GetDocument()), live.GetPut().GetBody()) ||
		got.Msg.GetDocument().GetUpdateTime() == nil || !proto.Equal(got.Msg.GetDocument().GetUpdateTime(), put.Msg.GetUpdateTimes()[0]) {
		t.Fatalf("live document changed after compact: Get = %v, %v", got, err)
	}
	if _, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: expired.GetKey()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("Get deleted document after compact = %v", err)
	}
}

func startMaintenanceTestDB(t *testing.T, dir string) (flashlightv1connect.DocumentServiceClient, *tarpstore.Store, func()) {
	t.Helper()
	store, err := (tarpstore.Options{}).OpenExistingWithObserver(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(testServerHandler(t, store, metrics.New()))
	stop := sync.OnceFunc(func() {
		server.Close()
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	t.Cleanup(stop)
	return flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL), store, stop
}

func maintenancePut(collection, id string, body []byte) *flashlightv1.Operation {
	return &flashlightv1.Operation{
		Key: &flashlightv1.DocumentKey{Collection: collection, Id: id},
		Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{
			Body:            documenttest.Object(string(body)),
			CurrentDocument: &flashlightv1.Precondition{ConditionType: &flashlightv1.Precondition_Exists{Exists: false}},
		}},
	}
}
