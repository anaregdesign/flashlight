package hitchstore

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore/hitchtest"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestDeleteRecreateAcrossRollback(t *testing.T) {
	space, writer := indexedFixture(t, 1)
	writer.now = func() time.Time { return time.UnixMicro(-20) }
	op := putOrder("one", "open", "old")
	ctx := t.Context()
	first, err := writer.Apply(ctx, []document.Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Apply(ctx, []document.Operation{{Key: op.Key, Kind: document.Delete}}); err != nil {
		t.Fatal(err)
	}
	reopened := openFixture(t, space)
	reopened.now = func() time.Time { return time.UnixMicro(-200) }
	svc := document.NewService("test", reopened)
	op.Precondition = &document.Precondition{Kind: document.ExistsCondition}
	op.UpdateMask = &document.FieldMask{}
	stamp, err := svc.Apply(ctx, []document.Operation{op})
	if err != nil || *stamp != *first+1 {
		t.Fatalf("recreation: %v, %v", stamp, err)
	}
	doc, err := svc.Get(ctx, op.Key)
	if err != nil || len(doc.Fields) != 0 || doc.CreateTime.AsTime().UnixMicro() != int64(*stamp) {
		t.Fatalf("recreation inherited deleted data: %v, %v", doc, err)
	}
	op.Precondition = &document.Precondition{Kind: document.UpdateTimeCondition, UpdateTime: *first}
	if _, err := svc.Apply(ctx, []document.Operation{op}); !errors.Is(err, document.ErrConflict) {
		t.Fatalf("stale precondition after recreation: %v", err)
	}
}

func TestListResumesAfterConsumedRows(t *testing.T) {
	_, store := indexedFixture(t, 0)
	ctx := t.Context()
	svc := document.NewService("test", store)
	var puts, deletes []document.Operation
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		op := putOrder(id, "open", "")
		puts = append(puts, op)
		if id != "c" && id != "e" {
			deletes = append(deletes, document.Operation{Key: op.Key, Kind: document.Delete})
		}
	}
	for _, ops := range [][]document.Operation{puts, deletes} {
		if _, err := svc.Apply(ctx, ops); err != nil {
			t.Fatal(err)
		}
	}
	// In the large page c fits, d is a marker, e exceeds the byte budget.
	budget := &document.PageBudget{Limit: 1, Prepare: func(doc *document.Document) (*document.Document, int, error) {
		return doc, 1, nil
	}}
	for _, size := range []uint32{1, 2, 6} {
		var ids []string
		token := ""
		for n := 0; ; n++ {
			page, err := svc.List(ctx, "orders", token, size, budget)
			if err != nil || n >= len(puts) {
				t.Fatalf("List size=%d did not progress: %v", size, err)
			}
			for _, doc := range page.Documents {
				ids = append(ids, doc.Key.Id)
			}
			if token = page.NextToken; token == "" {
				break
			}
		}
		if !slices.Equal(ids, []string{"c", "e"}) {
			t.Fatalf("size=%d: got %v", size, ids)
		}
	}
}

func TestRejectUnsupportedManifestAndCorruptMarkers(t *testing.T) {
	ctx := t.Context()
	space := hitchtest.New()
	_, err := space.Apply(ctx, &kv.ApplyRequest{Keyspace: space.Name(),
		Mutations: []*kv.Mutation{hitch.PutMutation(catalogKey, []byte(`{"version":1,"indexes":null}`))}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, space, nil); err == nil {
		t.Fatal("opened the shared-clock format")
	}
	key := document.Key{Collection: "orders", ID: "one"}
	encoded := storageKey(key)
	for _, record := range []*kv.Record{
		{Key: encoded, Value: []byte{0}},
		{Key: encoded, Value: deletionMarker(document.MinUpdateTime - 1)},
		{Key: encoded, Value: deletionMarker(document.MaxUpdateTime + 1)},
		{Key: catalogKey, Value: deletionMarker(1)},
	} {
		if _, err := decodeRow(record, key, encoded); err == nil {
			t.Fatalf("accepted corrupt marker %v", record)
		}
	}
	if _, err := decodeRecord(&kv.Record{Key: encoded, Value: deletionMarker(1)}, key, encoded); err == nil {
		t.Fatal("accepted marker as a covering document")
	}
}
