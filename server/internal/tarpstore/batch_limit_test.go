package tarpstore

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/tarp"
	"google.golang.org/protobuf/proto"
)

func TestApplyFitsMinimumSegmentTargetWithFullIndexes(t *testing.T) {
	ctx := t.Context()
	store := openStoreWithTarget(t, MinTargetSegmentBytes)
	service := document.NewService(store)
	collection := strings.Repeat("c", document.MaxCollectionBytes)
	indexed := strings.Repeat("\x00", document.MaxIndexStringBytes)
	oldBody := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{}}
	patchBody := &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{}}
	mask := &flashlightv1.DocumentMask{}
	fields := make([]document.IndexField, 0, document.MaxIndexFields)
	for i := range document.MaxIndexFields {
		name := fmt.Sprintf("field-%d", i)
		oldBody.Fields[name] = batchLimitString(indexed)
		patchBody.Fields[name] = batchLimitString("x" + indexed[1:])
		fields = append(fields, document.IndexField{Path: []string{name}, Type: document.StringField})
		mask.FieldPaths = append(mask.FieldPaths, &flashlightv1.FieldPath{Segments: []string{name}})
	}
	// Reserve a few bytes for the payload field's key, lengths, and tags.
	oldBody.Fields["payload"] = batchLimitString(strings.Repeat("x", document.MaxBodyBytes-proto.Size(oldBody)-32))
	if size := proto.Size(oldBody); size <= document.MaxBodyBytes-32 || size > document.MaxBodyBytes {
		t.Fatalf("document fixture size = %d", size)
	}
	puts := make([]document.Operation, document.MaxOperations)
	for i := range puts {
		key := document.Key{Collection: collection, ID: fmt.Sprintf("%0*d", document.MaxIDBytes, i)}
		puts[i] = document.Operation{Key: key, Kind: document.Put, Body: oldBody}
	}
	mustApply(t, service, puts...)
	for i := range document.MaxIndexes {
		definition := document.IndexDefinition{
			Collection: collection, Name: fmt.Sprintf("%0*d", document.MaxIndexNameBytes, i), Fields: fields,
		}
		if err := store.CreateIndex(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := store.loadIndexManifest(ctx, collection, strings.Repeat("0", document.MaxIndexNameBytes))
	if err != nil {
		t.Fatal(err)
	}
	manifest.Pending = manifest.Ready
	manifest.Pending[0] ^= 1
	pending := &indexBuild{index: manifest.index(manifest.Pending)}
	if err := store.beginIndexBuild(ctx, manifest, pending); err != nil {
		t.Fatal(err)
	}
	prefix := collectionPrefix(collection)
	lower, upper := tarp.PrefixRange(prefix)
	for lower != nil {
		lower, err = store.backfillIndexPage(ctx, pending, prefix, lower, upper)
		if err != nil {
			t.Fatal(err)
		}
	}

	request := &flashlightv1.ApplyRequest{}
	for _, put := range puts {
		request.Batch = append(request.Batch, &flashlightv1.Operation{
			Key: &flashlightv1.DocumentKey{Collection: put.Key.Collection, Id: put.Key.ID},
			Change: &flashlightv1.Operation_Put{Put: &flashlightv1.Put{
				Body: patchBody, UpdateMask: mask,
			}},
		})
	}
	if size := proto.Size(request); size >= 1<<20 {
		t.Fatalf("patch fixture must stay small on the wire, got %d bytes", size)
	}
	server := httptest.NewServer(testHandler(store, metrics.New()))
	defer server.Close()
	client := flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL)
	response, err := client.Apply(ctx, connect.NewRequest(request))
	if err != nil || response.Msg.GetUpdateTime().CheckValid() != nil {
		t.Fatalf("Apply at minimum segment target: %v, %v", response, err)
	}
	oldKey, err := pending.index.entryKey(oldBody, puts[0].Key.ID)
	if err != nil {
		t.Fatal(err)
	}
	newKey, err := pending.index.entryKey(patchBody, puts[0].Key.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.GetContext(ctx, oldKey); !errors.Is(err, tarp.ErrNotFound) {
		t.Fatalf("old entry in rebuilding index: %v", err)
	}
	if _, err := store.db.GetContext(ctx, newKey); err != nil {
		t.Fatalf("new entry in rebuilding index: %v", err)
	}
	if count := indexCount(t, ctx, store.db, pending.index); count != document.MaxOperations {
		t.Fatalf("rebuilding index has %d entries, want %d", count, document.MaxOperations)
	}
}

func TestApplyReportsStorageBatchLimit(t *testing.T) {
	// Bypass the configuration schema to exercise the storage error mapping.
	store := openStoreWithTarget(t, 1<<20)
	server := httptest.NewServer(testHandler(store, metrics.New()))
	defer server.Close()
	client := flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL)
	request := &flashlightv1.ApplyRequest{}
	body := `{"value":"` + strings.Repeat("a", 200<<10) + `"}`
	for i := range 6 {
		key := &flashlightv1.DocumentKey{Collection: "items", Id: fmt.Sprint(i)}
		request.Batch = append(request.Batch, putAbsent(key, body))
	}
	if _, err := client.Apply(t.Context(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("Tarp batch limit = %v", err)
	}
	key := request.Batch[0].GetKey()
	if _, err := client.Get(t.Context(), connect.NewRequest(&flashlightv1.GetRequest{Key: key})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("document after a rejected batch = %v", err)
	}
}

func openStoreWithTarget(t *testing.T, target int64) *Store {
	t.Helper()
	dir := t.TempDir()
	options := Options{TargetSegmentBytes: target}
	db, err := tarp.OpenContext(t.Context(), dir, options.tarpOptions())
	if err != nil {
		t.Fatal(err)
	}
	store, err := newStore(t.Context(), db, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeIndexedTestStore(t, store) })
	return store
}

func batchLimitString(value string) *flashlightv1.Value {
	return &flashlightv1.Value{Kind: &flashlightv1.Value_StringValue{StringValue: value}}
}
