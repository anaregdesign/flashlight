package tarpstore

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"

	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

func TestAdminMaintenanceOnOpenStore(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	dir := filepath.Join(root, "live")
	options := Options{}
	if err := options.Initialize(ctx, dir); err != nil {
		t.Fatal(err)
	}
	store := openIndexedTestStore(t, ctx, dir)
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(store)
	key := fixtureKey("one")
	const oldBody = `{"status":"pending","created":1}`
	oldUpdateTime := mustApply(t, service, document.Operation{Key: key, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(oldBody)})[0]
	status := store.AdminStatus()
	if status.Fenced || status.AvailableBytes == 0 || status.SelectedDataBytes == 0 {
		t.Fatalf("AdminStatus = %+v", status)
	}

	archive := filepath.Join(root, "backup")
	if err := store.Backup(ctx, archive); err != nil {
		t.Fatal(err)
	}
	info, err := store.VerifyBackup(ctx, archive)
	if err != nil || info.Sequence == 0 || info.LiveKeys < 2 {
		t.Fatalf("VerifyBackup = %+v, %v", info, err)
	}
	if err := store.Backup(ctx, archive); err == nil || store.Fenced() {
		t.Fatalf("backup destination collision = %v, fenced = %v", err, store.Fenced())
	}

	const newBody = `{"status":"completed","created":2}`
	newUpdateTime := mustApply(t, service, document.Operation{Key: key, Kind: document.Put, Precondition: matchingUpdateTime(oldUpdateTime), Body: documenttest.Object(newBody)})[0]
	if _, err := store.Compact(ctx); err != nil {
		t.Fatal(err)
	}
	page := mustQuery(t, service, queryStatus("completed"))
	if len(page.Documents) != 1 || readDocumentTime(t, page.Documents[0].GetUpdateTime()) != newUpdateTime || !proto.Equal(readDocumentBody(t, page.Documents[0]), documenttest.Object(newBody)) {
		t.Fatalf("live query after compaction = %+v", page)
	}
	if store.AdminStatus().Fenced {
		t.Fatal("compaction fenced the live handle")
	}

	restoreDir := filepath.Join(root, "restored")
	if err := options.Restore(ctx, archive, restoreDir); err != nil {
		t.Fatal(err)
	}
	restored := openIndexedTestStore(t, ctx, restoreDir)
	page = mustQuery(t, document.NewService(restored), queryStatus("pending"))
	if len(page.Documents) != 1 || readDocumentTime(t, page.Documents[0].GetUpdateTime()) != oldUpdateTime || !proto.Equal(readDocumentBody(t, page.Documents[0]), documenttest.Object(oldBody)) {
		t.Fatalf("restored query = %+v", page)
	}
}

func TestAdminIndexDefinitionsAreOrderedAndIndependent(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	options := Options{}
	if err := options.Initialize(ctx, dir); err != nil {
		t.Fatal(err)
	}
	store := openIndexedTestStore(t, ctx, dir)
	for _, key := range []document.Key{
		{Collection: "orders", ID: "z"},
		{Collection: "orders", ID: "a"},
		{Collection: "archive", ID: "q"},
	} {
		definition := fixtureIndex
		definition.Collection, definition.Name = key.Collection, key.ID
		if err := store.CreateIndex(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	definitions := store.AdminListIndexes("", "", "", 3)
	var keys []string
	for _, definition := range definitions {
		keys = append(keys, definition.Collection+"/"+definition.Name)
	}
	if !slices.Equal(keys, []string{"archive/q", "orders/a", "orders/z"}) {
		t.Fatalf("sorted indexes = %v", keys)
	}
	definitions[0].Fields[0].Path[0] = "changed"
	definitions[0].Fields[0].Type = document.Int64Field
	if field := store.AdminListIndexes("", "", "", 1)[0].Fields[0]; field.Path[0] != "status" || field.Type != document.StringField {
		t.Fatalf("changing a returned definition changed the store: %+v", field)
	}
	if page := store.AdminListIndexes("orders", "", "", 1); len(page) != 1 || page[0].Name != "a" {
		t.Fatalf("first filtered page = %+v", page)
	}
	if page := store.AdminListIndexes("orders", "orders", "a", 1); len(page) != 1 || page[0].Name != "z" {
		t.Fatalf("second filtered page = %+v", page)
	}
}

func TestAdminMaintenanceErrorPreservesPublicationOutcome(t *testing.T) {
	prior := &tarp.OpError{Operation: "compact", Outcome: tarp.Unknown, Err: errors.New("publish")}
	for _, tc := range []struct {
		name, operation string
		changesDatabase bool
		err, want       error
		fenced          bool
	}{
		{"uncertain archive", "backup", false, &tarp.OpError{Operation: "backup", Outcome: tarp.Unknown, Err: errors.New("archive")}, admin.ErrUncertain, false},
		{"uncertain checkpoint", "compact", true, errors.Join(prior, errors.New("close scratch")), admin.ErrUncertain, true},
		{"checkpoint published", "compact", true, &tarp.OpError{Operation: "compact", Outcome: tarp.Committed, Err: errors.New("cleanup")}, admin.ErrCommitted, false},
		{"historical checkpoint", "compact", true, errors.Join(tarp.ErrUnhealthy, prior), admin.ErrUnavailable, true},
		{"no space", "compact", true, tarp.ErrNoSpace, admin.ErrInsufficientSpace, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openIndexedTestStore(t, t.Context(), t.TempDir())
			err := store.adminMaintenanceError(tc.operation, tc.changesDatabase, tc.err)
			if !errors.Is(err, tc.want) || !errors.Is(err, tc.err) {
				t.Fatalf("maintenance error = %v, want %v and cause", err, tc.want)
			}
			if tc.want == admin.ErrUnavailable && errors.Is(err, admin.ErrUncertain) {
				t.Fatalf("new operation inherited historical uncertainty: %v", err)
			}
			if got := store.Fenced(); got != tc.fenced {
				t.Fatalf("fenced = %v, want %v", got, tc.fenced)
			}
		})
	}
}
