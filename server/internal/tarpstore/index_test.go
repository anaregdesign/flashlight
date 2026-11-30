package tarpstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

var fixtureIndex = document.IndexDefinition{
	Collection: "orders",
	Name:       "by_status_created",
	Fields: []document.IndexField{
		{Path: []string{"status"}, Type: document.StringField},
		{Path: []string{"created"}, Type: document.Int64Field},
	},
}

func TestIndexBuildRetryRebuildRestoreAndDrop(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	service := document.NewService(store)
	for offset := 0; offset <= indexBatchSize; offset += document.MaxOperations {
		var ops []document.Operation
		for i := offset; i < min(offset+document.MaxOperations, indexBatchSize+1); i++ {
			body := `{"status":"pending","created":0}`
			if i == indexBatchSize {
				body = fmt.Sprintf(`{"status":%q,"created":0}`, strings.Repeat("x", document.MaxIndexStringBytes+1))
			}
			ops = append(ops, document.Operation{Key: fixtureKey(fmt.Sprintf("order-%03d", i)), Kind: document.PutIfAbsent, Body: []byte(body)})
		}
		mustApply(t, service, ops...)
	}
	if err := (Options{}).CreateIndex(ctx, dir, fixtureIndex); err == nil {
		t.Fatal("index build took an active database lease")
	}
	closeIndexedTestStore(t, store)
	if err := (Options{}).CreateIndex(ctx, dir, fixtureIndex); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("partial index build error = %v", err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	service = document.NewService(store)
	partial, err := readIndexManifest(ctx, store.db, fixtureIndex.Collection, fixtureIndex.Name)
	if err != nil || partial.Ready != (indexGeneration{}) || partial.Pending == (indexGeneration{}) {
		t.Fatalf("partial manifest = %+v, %v", partial, err)
	}
	if indexCount(t, ctx, store.db, partial.index(partial.Pending)) != indexBatchSize {
		t.Fatal("expected a completed batch in the unpublished generation")
	}
	if _, err := service.Query(ctx, queryStatus("pending"), nil); !errors.Is(err, document.ErrIndexNotReady) {
		t.Fatalf("query published a partial index: %v", err)
	}
	lastKey := fixtureKey(fmt.Sprintf("order-%03d", indexBatchSize))
	doc, err := service.Get(ctx, lastKey)
	if err != nil {
		t.Fatal(err)
	}
	mustApply(t, service, replaceDocument(doc, `{"status":"pending","created":0}`))
	closeIndexedTestStore(t, store)
	if err := (Options{}).CreateIndex(ctx, dir, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	service = document.NewService(store)
	if indexCount(t, ctx, store.db, partial.index(partial.Pending)) != 0 {
		t.Fatal("retry left stale entries from the partial create")
	}
	q := queryStatus("pending")
	q.PageSize = 1
	page := mustQuery(t, service, q)
	if len(page.Documents) != 1 || page.NextToken == "" {
		t.Fatalf("ready generation first page = %+v", page)
	}
	q.PageToken = page.NextToken
	ready, err := readIndexManifest(ctx, store.db, fixtureIndex.Collection, fixtureIndex.Name)
	if err != nil {
		t.Fatal(err)
	}
	closeIndexedTestStore(t, store)

	// Leave the durable state an interrupted rebuild has after its first write.
	interrupted := ready
	interrupted.Pending = indexGeneration{3}
	err = (Options{}).withOfflineIndexDB(ctx, dir, func(db *tarp.DB) error {
		if err := writeIndexManifest(ctx, db, interrupted); err != nil {
			return err
		}
		key, err := interrupted.index(interrupted.Pending).entryKey(map[string]any{"status": "pending", "created": json.Number("0")}, "order-001")
		if err != nil {
			return err
		}
		return db.Put(key, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	service = document.NewService(store)
	if got := mustQuery(t, service, q).Documents[0].Key.ID; got != "order-001" {
		t.Fatalf("interrupted rebuild changed ready query: got %s", got)
	}
	closeIndexedTestStore(t, store)
	if err := (Options{}).RebuildIndex(ctx, dir, fixtureIndex.Collection, fixtureIndex.Name); err != nil {
		t.Fatal(err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	service = document.NewService(store)
	if _, err := service.Query(ctx, q, nil); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("rebuild did not invalidate the cursor: %v", err)
	}
	if indexCount(t, ctx, store.db, interrupted.index(interrupted.Pending)) != 0 || indexCount(t, ctx, store.db, ready.index(ready.Ready)) != 0 {
		t.Fatal("rebuild retained inactive generations")
	}
	q.PageToken = ""
	currentPage := mustQuery(t, service, q)
	current := currentPage.Documents[0]
	closeIndexedTestStore(t, store)
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := (Options{}).Backup(ctx, dir, backupDir); err != nil {
		t.Fatal(err)
	}
	restoredDir := filepath.Join(t.TempDir(), "restored")
	if err := (Options{}).Restore(ctx, backupDir, restoredDir); err != nil {
		t.Fatal(err)
	}
	restore := openIndexedTestStore(t, ctx, restoredDir)
	restored := mustQuery(t, document.NewService(restore), q).Documents[0]
	if restored.Revision != current.Revision || !bytes.Equal(restored.Body, current.Body) {
		t.Fatal("restored index points to a different document")
	}
	if err := (Options{}).DropIndex(ctx, dir, fixtureIndex.Collection, fixtureIndex.Name); err != nil {
		t.Fatal(err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	if _, err := document.NewService(store).Query(ctx, q, nil); !errors.Is(err, document.ErrIndexNotReady) {
		t.Fatalf("dropped index remains ready: %v", err)
	}
	lower, upper := tarp.PrefixRange(indexNameKey(indexEntryPrefix, fixtureIndex.Collection, fixtureIndex.Name))
	for key, err := range store.db.KeysRange(ctx, lower, upper) {
		t.Fatalf("dropped index retains key %x: %v", key, err)
	}
	closeIndexedTestStore(t, store)
	if err := (Options{}).CreateIndex(ctx, dir, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	q.PageToken = currentPage.NextToken
	if _, err := document.NewService(store).Query(ctx, q, nil); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("drop and recreate did not invalidate the cursor: %v", err)
	}
}

func TestIndexedApplyAtomicTransitions(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	closeIndexedTestStore(t, openIndexedTestStore(t, ctx, dir))
	if err := (Options{}).CreateIndex(ctx, dir, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(openIndexedTestStore(t, ctx, dir))
	first := document.Operation{Key: fixtureKey("first"), Kind: document.PutIfAbsent, Body: []byte(`{"status":"pending","created":2}`)}
	second := document.Operation{Key: fixtureKey("second"), Kind: document.PutIfAbsent, Body: []byte(`{"status":"pending"}`)}
	revisions := mustApply(t, service, first, second)
	requireIndexedIDs(t, service, queryStatus("pending"), "first")

	stale := revisions[0]
	stale[0] ^= 1
	outside := document.Operation{Key: document.Key{Collection: "another", ID: "rollback"}, Kind: document.PutIfAbsent, Body: []byte("{}")}
	move := document.Operation{Key: first.Key, Kind: document.PutIfRevisionMatches, Expected: stale, Body: []byte(`{"status":"done","created":2}`)}
	if _, err := service.Apply(ctx, []document.Operation{outside, move}); !errors.Is(err, document.ErrConflict) {
		t.Fatalf("stale Apply error = %v", err)
	}
	if _, err := service.Get(ctx, outside.Key); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("stale Apply inserted another document: %v", err)
	}
	requireIndexedIDs(t, service, queryStatus("pending"), "first")
	requireIndexedIDs(t, service, queryStatus("done"))

	move.Expected = revisions[0]
	future := document.Operation{Key: second.Key, Kind: document.PutIfRevisionMatches, Expected: revisions[1],
		Body: []byte(fmt.Sprintf(`{"status":%q,"created":1}`, strings.Repeat("x", document.MaxIndexStringBytes+1)))}
	if _, err := service.Apply(ctx, []document.Operation{move, future}); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("oversized Apply error = %v", err)
	}
	requireIndexedIDs(t, service, queryStatus("pending"), "first")
	requireIndexedIDs(t, service, queryStatus("done"))

	future.Body = []byte(`{"status":"pending","created":1}`)
	revisions = mustApply(t, service, move, future)
	requireIndexedIDs(t, service, queryStatus("pending"), "second")
	requireIndexedIDs(t, service, queryStatus("done"), "first")

	future.Expected = revisions[1]
	future.Body = []byte(`{"status":"pending","created":9}`)
	future.Expected = mustApply(t, service, future)[0]
	byCreated := queryStatus("pending")
	byCreated.EqualPrefix = append(byCreated.EqualPrefix, document.Scalar{Type: document.Int64Field, Int64: 1})
	requireIndexedIDs(t, service, byCreated)
	byCreated.EqualPrefix[1].Int64 = 9
	requireIndexedIDs(t, service, byCreated, "second")

	future.Body = []byte(`{"status":"pending","created":null}`)
	mustApply(t, service, document.Operation{Key: first.Key, Kind: document.Delete, Expected: revisions[0]}, future)
	requireIndexedIDs(t, service, queryStatus("pending"))
	requireIndexedIDs(t, service, queryStatus("done"))
}

func TestIndexedQueryReadsOneSnapshot(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	closeIndexedTestStore(t, openIndexedTestStore(t, ctx, dir))
	if err := (Options{}).CreateIndex(ctx, dir, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(openIndexedTestStore(t, ctx, dir))
	key := fixtureKey("racer")
	pending, done := `{"status":"pending","created":1}`, `{"status":"done","created":1}`
	rev := mustApply(t, service, document.Operation{Key: key, Kind: document.PutIfAbsent, Body: []byte(pending)})[0]
	doneWrites := make(chan error, 1)
	go func() {
		for i := range 30 {
			body := done
			if i%2 == 1 {
				body = pending
			}
			revs, err := service.Apply(ctx, []document.Operation{{Key: key, Kind: document.PutIfRevisionMatches, Expected: rev, Body: []byte(body)}})
			if err != nil {
				doneWrites <- err
				return
			}
			rev = revs[0]
		}
		doneWrites <- nil
	}()
	for range 100 {
		page := mustQuery(t, service, queryStatus("pending"))
		if len(page.Documents) > 1 || (len(page.Documents) == 1 && string(page.Documents[0].Body) != pending) {
			t.Errorf("query mixed index and document versions: %+v", page)
		}
	}
	if err := <-doneWrites; err != nil {
		t.Fatal(err)
	}
}

func fixtureKey(id string) document.Key {
	return document.Key{Collection: fixtureIndex.Collection, ID: id}
}

func queryStatus(status string) document.Query {
	return document.Query{Collection: fixtureIndex.Collection, Index: fixtureIndex.Name,
		EqualPrefix: []document.Scalar{{Type: document.StringField, String: status}}}
}

func openIndexedTestStore(t testing.TB, ctx context.Context, dir string) *Store {
	t.Helper()
	store, err := openTestStore(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeIndexedTestStore(t, store) })
	return store
}

func closeIndexedTestStore(t testing.TB, store *Store) {
	t.Helper()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

func mustApply(t testing.TB, service *document.Service, ops ...document.Operation) []document.Revision {
	t.Helper()
	revisions, err := service.Apply(t.Context(), ops)
	if err != nil {
		t.Fatal(err)
	}
	return revisions
}

func mustQuery(t testing.TB, service *document.Service, query document.Query) document.Page {
	t.Helper()
	result, err := service.Query(t.Context(), query, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func requireIndexedIDs(t *testing.T, service *document.Service, q document.Query, want ...string) {
	t.Helper()
	page := mustQuery(t, service, q)
	var got []string
	for _, doc := range page.Documents {
		got = append(got, doc.Key.ID)
	}
	if !slices.Equal(got, want) || page.NextToken != "" {
		t.Fatalf("Query(%v) = %v, want %v", q.EqualPrefix, got, want)
	}
}

func replaceDocument(doc document.Document, body string) document.Operation {
	return document.Operation{Key: doc.Key, Kind: document.PutIfRevisionMatches, Expected: doc.Revision, Body: []byte(body)}
}

func indexCount(t *testing.T, ctx context.Context, db *tarp.DB, idx readyIndex) int {
	t.Helper()
	lower, upper := tarp.PrefixRange(idx.prefix())
	count := 0
	for _, err := range db.KeysRange(ctx, lower, upper) {
		if err != nil {
			t.Fatal(err)
		}
		count++
	}
	return count
}

func TestIndexCatalogLimitsAndUnsupportedFormat(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	closeIndexedTestStore(t, openIndexedTestStore(t, ctx, dir))
	def := fixtureIndex
	def.Fields = []document.IndexField{def.Fields[0], def.Fields[0]}
	if err := (Options{}).CreateIndex(ctx, dir, def); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("repeated index field = %v", err)
	}
	def.Fields = []document.IndexField{{Path: []string{strings.Repeat("x", document.MaxFieldPathBytes+1)}, Type: document.StringField}}
	if err := (Options{}).CreateIndex(ctx, dir, def); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("oversized index path = %v", err)
	}
	def = fixtureIndex
	for i := range document.MaxIndexes {
		def.Name = fmt.Sprintf("index-%d", i)
		if err := (Options{}).CreateIndex(ctx, dir, def); err != nil {
			t.Fatal(err)
		}
	}
	def.Name = "excess"
	if err := (Options{}).CreateIndex(ctx, dir, def); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("excess index = %v", err)
	}
	err := (Options{}).withOfflineIndexDB(ctx, dir, func(db *tarp.DB) error {
		return db.Put(indexMetadataKey(def.Collection, def.Name), []byte(`{"version":2}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	if store, err := (Options{}).OpenExistingWithObserver(ctx, dir, nil); err == nil {
		closeIndexedTestStore(t, store)
		t.Fatal("unsupported index metadata opened for writes")
	}
	if err := (Options{}).DropIndex(ctx, dir, def.Collection, "index-0"); err == nil {
		t.Fatal("index modified despite an unsupported catalog format")
	}
	if err := (Options{}).withOfflineIndexDB(ctx, dir, func(db *tarp.DB) error {
		_, err := db.Get(indexMetadataKey(def.Collection, "index-0"))
		return err
	}); err != nil {
		t.Fatalf("unsupported metadata left the lease held or modified existing index: %v", err)
	}
	// The physical backup remains valid for Tarp, but Flashlight cannot use it.
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := (Options{}).Backup(ctx, dir, backupDir); err != nil {
		t.Fatal(err)
	}
	restoredDir := filepath.Join(t.TempDir(), "restored")
	if err := (Options{}).Restore(ctx, backupDir, restoredDir); err == nil || !strings.Contains(err.Error(), "unsupported index metadata version") {
		t.Fatalf("Restore reported success for an unsupported catalog: %v", err)
	}
}
