package tarpstore

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"
)

func TestListDoesNotDecodeCountLookahead(t *testing.T) {
	ctx := t.Context()
	store := openIndexedTestStore(t, ctx, filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	a := document.Key{Collection: "accounts", ID: "a"}
	b := document.Key{Collection: "accounts", ID: "b"}
	nextCollection := document.Key{Collection: "addresses", ID: "a"}
	mustApply(t, service,
		document.Operation{Kind: document.Put, Key: a, Body: &flashlightv1.MapValue{}},
		document.Operation{Kind: document.Put, Key: nextCollection, Body: &flashlightv1.MapValue{}},
	)
	if err := store.db.Put(storageKey(b), []byte{0xff}); err != nil {
		t.Fatal(err)
	}
	first, err := service.List(ctx, a.Collection, "", 1, nil)
	if err != nil || len(first.Documents) != 1 || first.Documents[0].GetKey().GetId() != a.ID || first.NextToken == "" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if _, err := service.List(ctx, a.Collection, first.NextToken, 1, nil); !errors.Is(err, errInvalidDocumentRecord) {
		t.Fatalf("malformed page error = %v", err)
	}
	encoded, err := encode(b, 1, 1, &flashlightv1.MapValue{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.db.Put(storageKey(b), encoded); err != nil {
		t.Fatal(err)
	}
	last, err := service.List(ctx, a.Collection, first.NextToken, 1, nil)
	if err != nil || len(last.Documents) != 1 || last.Documents[0].GetKey().GetId() != b.ID || last.NextToken != "" {
		t.Fatalf("last page = %+v, %v", last, err)
	}
}

func TestBatchGetOrderAndMissing(t *testing.T) {
	store := openIndexedTestStore(t, t.Context(), filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	a := document.Key{Collection: "accounts", ID: "a"}
	b := document.Key{Collection: "users", ID: "b"}
	missing := document.Key{Collection: "accounts", ID: "missing"}
	updateTime := *mustApply(t, service, document.Operation{Kind: document.Put, Key: a, Body: &flashlightv1.MapValue{}},
		document.Operation{Kind: document.Put, Key: b, Body: &flashlightv1.MapValue{}})
	keys := []document.Key{b, missing, a, b}
	results, err := service.BatchGet(t.Context(), keys)
	if err != nil {
		t.Fatal(err)
	}
	i := 0
	for result, err := range results {
		if err != nil {
			t.Fatal(err)
		}
		if i >= len(keys) {
			t.Fatalf("BatchGet returned more than %d results", len(keys))
		}
		key := keys[i]
		if result.Key != key || result.Found != (key != missing) {
			t.Errorf("result %d = %+v, want key %v", i, result, key)
		}
		if result.Found && (document.KeyFromProto(result.Document.GetKey()) != key || readDocumentTime(t, result.Document.GetUpdateTime()) != updateTime) {
			t.Errorf("result %d returned the wrong document: %+v", i, result.Document)
		}
		if !result.Found && result.Document != nil {
			t.Errorf("result %d contains a document for a missing key", i)
		}
		i++
	}
	if i != len(keys) {
		t.Fatalf("BatchGet returned %d results, want %d", i, len(keys))
	}
	if _, err := service.BatchGet(t.Context(), []document.Key{a, {Collection: "invalid/name", ID: "a"}}); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("invalid batch key = %v", err)
	}
	if _, err := service.BatchGet(t.Context(), make([]document.Key, document.MaxBatchGetKeys+1)); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("oversized batch = %v", err)
	}
}

func TestBatchGetUsesOneSnapshotWhileYielding(t *testing.T) {
	ctx := t.Context()
	store := openIndexedTestStore(t, ctx, filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	a := document.Key{Collection: "items", ID: "a"}
	b := document.Key{Collection: "items", ID: "b"}
	put := func(key document.Key) document.Operation {
		return document.Operation{Kind: document.Put, Key: key, Body: &flashlightv1.MapValue{}}
	}
	original := *mustApply(t, service, put(a), put(b))
	results, err := service.BatchGet(ctx, []document.Key{a, b})
	if err != nil {
		t.Fatal(err)
	}
	var updated document.UpdateTime
	count := 0
	for result, err := range results {
		if err != nil {
			t.Fatal(err)
		}
		if !result.Found || readDocumentTime(t, result.Document.GetUpdateTime()) != original {
			t.Fatalf("result %d did not come from the original snapshot: %v", count, result)
		}
		if count == 0 {
			updated = *mustApply(t, service, put(b))
		}
		count++
	}
	current, err := service.Get(ctx, b)
	if count != 2 || err != nil || updated == original || readDocumentTime(t, current.GetUpdateTime()) != updated {
		t.Fatalf("BatchGet returned %d results, current b = %v, %v, want updated time %v", count, current, err, updated)
	}
}

func TestSharedPreconditionsAndMaskedPut(t *testing.T) {
	ctx := t.Context()
	store := openIndexedTestStore(t, ctx, filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	key := fixtureKey("order")
	missing := fixtureKey("missing")
	present := &document.Precondition{Kind: document.ExistsCondition, Exists: true}
	const before = `{"status":"pending","created":42,"info":{"owner":"Ada","remove":true}}`
	first := *mustApply(t, service, document.Operation{Kind: document.Put, Key: key, Body: documenttest.Object(before)})
	for _, test := range []struct {
		op  document.Operation
		err error
	}{
		{document.Operation{Kind: document.Check, Key: key}, document.ErrInvalidArgument},
		{document.Operation{Kind: document.Check, Key: key, Precondition: missingDocumentCondition()}, document.ErrAlreadyExists},
		{document.Operation{Kind: document.Delete, Key: missing, Precondition: present}, document.ErrNotFound},
		{document.Operation{Kind: document.Delete, Key: key, Precondition: matchingUpdateTime(first - 1)}, document.ErrConflict},
	} {
		if _, err := service.Apply(ctx, []document.Operation{test.op}); !errors.Is(err, test.err) {
			t.Errorf("Apply ordinary precondition %+v = %v, want %v", test.op, err, test.err)
		}
	}
	beforeCommit := store.Stats().WriteCommits
	mustApply(t, service, document.Operation{Kind: document.Delete, Key: missing})
	mustApply(t, service, document.Operation{Kind: document.Check, Key: missing, Precondition: missingDocumentCondition()})
	if got := store.Stats().WriteCommits; got != beforeCommit {
		t.Fatalf("write commits after absence checks and idempotent delete = %d, want %d", got, beforeCommit)
	}
	mask, err := document.ParseFieldMask([][]string{{"status"}, {"info", "remove"}, {"info", "new"}})
	if err != nil {
		t.Fatal(err)
	}
	const incoming = `{"status":"done","created":999,"info":{"new":true}}`
	updated := *mustApply(t, service, document.Operation{
		Kind: document.Put, Key: key, Body: documenttest.Object(incoming), Precondition: present, UpdateMask: &mask,
	})
	const merged = `{"status":"done","created":42,"info":{"owner":"Ada","new":true}}`
	doc, err := service.Get(ctx, key)
	if err != nil || readDocumentTime(t, doc.GetCreateTime()) != first || readDocumentTime(t, doc.GetUpdateTime()) != updated || !proto.Equal(readDocumentBody(t, doc), documenttest.Object(merged)) {
		t.Fatalf("masked Put = %+v, %v", doc, err)
	}
	requireIndexedIDs(t, service, queryStatus("pending"))
	requireIndexedIDs(t, service, queryStatus("done"), key.ID)
	emptyMask, err := document.ParseFieldMask(nil)
	if err != nil {
		t.Fatal(err)
	}
	last := *mustApply(t, service, document.Operation{
		Kind: document.Put, Key: key, Body: &flashlightv1.MapValue{}, UpdateMask: &emptyMask,
	})
	if doc, err := service.Get(ctx, key); err != nil || last <= updated || readDocumentTime(t, doc.GetUpdateTime()) != last || !proto.Equal(readDocumentBody(t, doc), documenttest.Object(merged)) {
		t.Fatalf("empty explicit update mask = %+v, %v", doc, err)
	}

	created := *mustApply(t, service, document.Operation{Kind: document.Put, Key: missing, Body: documenttest.Object(incoming), UpdateMask: &mask})
	doc, err = service.Get(ctx, missing)
	if err != nil || readDocumentTime(t, doc.GetCreateTime()) != created || readDocumentTime(t, doc.GetUpdateTime()) != created || !proto.Equal(readDocumentBody(t, doc), documenttest.Object(`{"status":"done","info":{"new":true}}`)) {
		t.Fatalf("masked creation = %+v, %v", doc, err)
	}
	mustApply(t, service, document.Operation{Kind: document.Put, Key: missing, Body: &flashlightv1.MapValue{}})
	if doc, err := service.Get(ctx, missing); err != nil || readDocumentTime(t, doc.GetCreateTime()) != created || len(readDocumentBody(t, doc).GetFields()) != 0 {
		t.Fatalf("unconditional overwrite = %+v, %v", doc, err)
	}
	if got := mustApply(t, service, document.Operation{Kind: document.Delete, Key: key}); got != nil {
		t.Fatalf("unconditional delete returned update times: %v", got)
	}
	requireIndexedIDs(t, service, queryStatus("done"))
}

func TestOversizedMaskedPutRejectsWholeBatch(t *testing.T) {
	ctx := t.Context()
	store := openIndexedTestStore(t, ctx, filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	a, b := fixtureKey("a"), fixtureKey("b")
	body := func(field string) *flashlightv1.MapValue {
		return &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
			field: {Kind: &flashlightv1.Value_StringValue{StringValue: strings.Repeat("x", 130<<10)}},
		}}
	}
	initial := *mustApply(t, service, document.Operation{Kind: document.Put, Key: b, Body: body("existing")})
	mask, err := document.ParseFieldMask([][]string{{"new"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Apply(ctx, []document.Operation{
		{Kind: document.Put, Key: a, Body: &flashlightv1.MapValue{}},
		{Kind: document.Put, Key: b, Body: body("new"), UpdateMask: &mask},
	})
	if !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("oversized merged body = %v", err)
	}
	if _, err := service.Get(ctx, a); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("first write survived rejected batch: %v", err)
	}
	if doc, err := service.Get(ctx, b); err != nil || readDocumentTime(t, doc.GetUpdateTime()) != initial || readDocumentBody(t, doc).GetFields()["new"] != nil {
		t.Fatalf("second write changed stored document: %+v, %v", doc, err)
	}
}
