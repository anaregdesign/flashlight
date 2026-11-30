package main

import (
	"bytes"
	"errors"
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

	client, stop := startMaintenanceTestDB(t, original)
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
	if err := run(ctx, []string{"backup", "-data", original, "-backup", backup}); !errors.Is(err, tarp.ErrLocked) {
		t.Fatalf("backup while serving = %v, want ErrLocked", err)
	}
	stop()

	if err := run(ctx, []string{"backup", "-data", original, "-backup", backup}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, []string{"backup", "-data", original, "-backup", backup}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("backup over existing destination = %v, want ErrExist", err)
	}
	var verification bytes.Buffer
	if err := runMaintenance(ctx, "verify-backup", []string{"-backup", backup}, &verification); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(verification.String(), "sequence 3 with 3 live documents") {
		t.Fatalf("verification output = %q", verification.String())
	}

	client, stop = startMaintenanceTestDB(t, original)
	if _, err := client.Apply(ctx, connect.NewRequest(&flashlightv1.ApplyRequest{
		Operations: []*flashlightv1.Operation{maintenancePut("records", "later", []byte(`{}`))},
	})); err != nil {
		t.Fatal(err)
	}
	stop()

	if err := run(ctx, []string{"restore", "-backup", backup, "-data", restored}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, []string{"restore", "-backup", backup, "-data", restored}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("restore over existing destination = %v, want ErrExist", err)
	}

	client, stop = startMaintenanceTestDB(t, restored)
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
		if err := run(ctx, []string{"backup", "-data", source, "-backup", backup}); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("backup from %q = %v, want ErrNotExist", source, err)
		}
	}
	if _, err := os.Stat(backup); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("backup destination exists after failed source open: %v", err)
	}
	_, stop := startMaintenanceTestDB(t, original)
	stop()
	if err := run(ctx, []string{"backup", "-data", original, "-backup", backup}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "BACKUP"), []byte("corrupt backup metadata"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runMaintenance(ctx, "verify-backup", []string{"-backup", backup}, io.Discard); err == nil {
		t.Fatal("corrupt backup verified")
	}
	if err := run(ctx, []string{"restore", "-backup", backup, "-data", destination}); err == nil {
		t.Fatal("corrupt backup restored")
	}
	if _, err := os.Stat(destination); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("restore published the corrupt destination: %v", err)
	}
}

func startMaintenanceTestDB(t *testing.T, dir string) (flashlightv1connect.DocumentServiceClient, func()) {
	t.Helper()
	store, err := tarpstore.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(newHandler(store, metrics.New()))
	stop := sync.OnceFunc(func() {
		server.Close()
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	t.Cleanup(stop)
	return flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL), stop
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
