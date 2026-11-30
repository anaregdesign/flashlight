package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
	"github.com/anaregdesign/tarp"
)

func TestOfflineBackupAndRestore(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	original := filepath.Join(root, "original")
	backup := filepath.Join(root, "backup")
	restored := filepath.Join(root, "restored")
	backupEnv := withTestOperation("backup", testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": original, "FLASHLIGHT_BACKUP_DIR": backup}))
	restoreEnv := withTestOperation("restore", testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": restored, "FLASHLIGHT_BACKUP_DIR": backup}))

	initTestDatabase(t, original)
	client, _, stop := startMaintenanceTestDB(t, original)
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
	if err := run(ctx, backupEnv, io.Discard); !errors.Is(err, tarp.ErrLocked) {
		t.Fatalf("backup while serving = %v, want ErrLocked", err)
	}
	stop()

	if err := run(ctx, backupEnv, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, backupEnv, io.Discard); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("backup over existing destination = %v, want ErrExist", err)
	}
	var verification bytes.Buffer
	verifyEnv := withTestOperation("verify-backup", testEnv(map[string]string{"FLASHLIGHT_BACKUP_DIR": backup}))
	if err := run(ctx, verifyEnv, &verification); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(verification.String(), "sequence 3 with 3 live keys") {
		t.Fatalf("verification output = %q", verification.String())
	}

	client, _, stop = startMaintenanceTestDB(t, original)
	if _, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{
		Operations: []*flashlightv1.Operation{maintenancePut("records", "later", []byte(`{}`))},
	})); err != nil {
		t.Fatal(err)
	}
	stop()

	if err := run(ctx, restoreEnv, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, restoreEnv, io.Discard); !errors.Is(err, fs.ErrExist) {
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
	if !bytes.Equal(docs[0].GetJsonBody(), payload) || !bytes.Equal(docs[0].GetRevision(), result.Msg.GetRevisions()[1]) ||
		!bytes.Equal(docs[1].GetRevision(), result.Msg.GetRevisions()[0]) {
		t.Fatal("restored record body or revision changed")
	}
	event, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{
		Key: &flashlightv1.DocumentKey{Collection: "audit", Id: "batch"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(event.Msg.GetDocument().GetJsonBody(), audit) ||
		!bytes.Equal(event.Msg.GetDocument().GetRevision(), result.Msg.GetRevisions()[2]) {
		t.Fatal("the cross-collection operation changed during restore")
	}
}

func TestOfflineMaintenanceRejectsInvalidPaths(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	missing := filepath.Join(root, "missing")
	empty := filepath.Join(root, "empty")
	backup := filepath.Join(root, "backup")
	original := filepath.Join(root, "original")
	destination := filepath.Join(root, "new")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{missing, empty} {
		lookup := testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": source, "FLASHLIGHT_BACKUP_DIR": backup})
		if err := run(ctx, withTestOperation("backup", lookup), io.Discard); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("backup from %q = %v, want ErrNotExist", source, err)
		}
		if err := run(ctx, withTestOperation("compact", lookup), io.Discard); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("compact %q = %v, want ErrNotExist", source, err)
		}
	}
	if _, err := os.Stat(backup); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("backup destination exists after failed source open: %v", err)
	}
	initTestDatabase(t, original)
	_, _, stop := startMaintenanceTestDB(t, original)
	stop()
	backupSettings := testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": original, "FLASHLIGHT_BACKUP_DIR": backup})
	if err := run(ctx, withTestOperation("backup", backupSettings), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "BACKUP"), []byte("corrupt backup metadata"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, withTestOperation("verify-backup", backupSettings), io.Discard); err == nil {
		t.Fatal("corrupt backup verified")
	}
	restoreEnv := withTestOperation("restore", testEnv(map[string]string{"FLASHLIGHT_DATA_DIR": destination, "FLASHLIGHT_BACKUP_DIR": backup}))
	if err := run(ctx, restoreEnv, io.Discard); err == nil {
		t.Fatal("corrupt backup restored")
	}
	if _, err := os.Stat(destination); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("restore published the corrupt destination: %v", err)
	}
}

func TestOfflineCompactReclaimsActiveSegment(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	initTestDatabase(t, dir)
	client, store, stop := startMaintenanceTestDB(t, dir)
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
			ExpectedRevision: put.Msg.GetRevisions()[1],
		}},
	}}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: expired.GetKey()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("Get deleted document immediately after Apply = %v", err)
	}
	compactEnv := withTestOperation("compact", dbTestEnv(dir))
	if err := run(ctx, compactEnv, io.Discard); !errors.Is(err, tarp.ErrLocked) {
		t.Fatalf("compact while serving = %v, want ErrLocked", err)
	}
	before := store.Stats()
	if before.SelectedSegments != 1 || before.TombstoneBytes == 0 || before.ObsoletePutBytes == 0 {
		t.Fatalf("wanted obsolete data in one active segment, got %+v", before)
	}
	stop()
	var output bytes.Buffer
	if err := run(ctx, compactEnv, &output); err != nil {
		t.Fatal(err)
	}
	var unlinked, pinned int64
	if _, err := fmt.Sscanf(output.String(), "compaction unlinked %d bytes; %d retired DATA bytes remain pinned", &unlinked, &pinned); err != nil || unlinked <= 0 || pinned != 0 {
		t.Fatalf("expected reclaim and no remaining pins, got %q (%v)", output.String(), err)
	}
	client, store, stop = startMaintenanceTestDB(t, dir)
	defer stop()
	after := store.Stats()
	if after.SelectedDataBytes >= before.SelectedDataBytes || after.ObsoletePutBytes != 0 || after.TombstoneBytes != 0 {
		t.Fatalf("compaction did not reclaim obsolete DATA: before=%+v, after=%+v", before, after)
	}
	got, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: live.GetKey()}))
	if err != nil || !bytes.Equal(got.Msg.GetDocument().GetJsonBody(), live.GetPut().GetJsonBody()) ||
		!bytes.Equal(got.Msg.GetDocument().GetRevision(), put.Msg.GetRevisions()[0]) {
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
			JsonBody:  body,
			Condition: &flashlightv1.Put_IfAbsent{IfAbsent: &flashlightv1.IfAbsent{}},
		}},
	}
}
