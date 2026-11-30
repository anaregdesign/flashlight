package tarpstore

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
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

func indexEntryBody(status string) *flashlightv1.MapValue {
	return &flashlightv1.MapValue{Fields: map[string]*flashlightv1.Value{
		"status":  {Kind: &flashlightv1.Value_StringValue{StringValue: status}},
		"created": {Kind: &flashlightv1.Value_IntegerValue{IntegerValue: 0}},
	}}
}

func TestIndexedApplyAndBackfillMetrics(t *testing.T) {
	telemetry := metrics.New()
	store, err := openTestStore(t.Context(), t.TempDir(), telemetry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeIndexedTestStore(t, store) })
	service := document.NewService(store)
	key := fixtureKey("order-1")
	revision := mustApply(t, service, document.Operation{Key: key, Kind: document.Put, Body: indexEntryBody("pending")})
	if err := store.CreateIndex(t.Context(), fixtureIndex); err != nil {
		t.Fatal(err)
	}
	mustApply(t, service, document.Operation{Key: key, Kind: document.Put, Precondition: matchingUpdateTime(*revision), Body: indexEntryBody("paid")})

	server := httptest.NewServer(testHandler(store, telemetry))
	t.Cleanup(server.Close)
	lines := strings.Split(scrapeMetrics(t, server), "\n")
	for _, want := range []string{
		`flashlight_storage_apply_records_total{kind="document"} 2`,
		`flashlight_storage_apply_records_total{kind="index"} 2`,
		`flashlight_storage_apply_records_total{kind="metadata"} 2`,
		`flashlight_storage_phase_duration_seconds_count{operation="Apply",phase="prepare"} 2`,
		`flashlight_storage_phase_duration_seconds_count{operation="IndexBuild",phase="backfill_page"} 1`,
		`flashlight_storage_read_work_total{operation="IndexBuild"} 1`,
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("scrape missing %q", want)
		}
	}
}

func TestIndexBuildRetryRebuildRestoreAndDrop(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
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
			ops = append(ops, document.Operation{Key: fixtureKey(fmt.Sprintf("order-%03d", i)), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(body)})
		}
		mustApply(t, service, ops...)
	}
	if err := store.CreateIndex(ctx, fixtureIndex); !errors.Is(err, admin.ErrIndexIncompatible) {
		t.Fatalf("partial index build error = %v", err)
	}
	if _, err := readIndexManifest(ctx, store.db, fixtureIndex.Collection, fixtureIndex.Name); !errors.Is(err, tarp.ErrNotFound) {
		t.Fatalf("failed build retained a manifest: %v", err)
	}
	lastKey := fixtureKey(fmt.Sprintf("order-%03d", indexBatchSize))
	doc, err := service.Get(ctx, lastKey)
	if err != nil {
		t.Fatal(err)
	}
	mustApply(t, service, replaceDocument(t, doc, `{"status":"pending","created":0}`))

	buildCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	resume, result := pauseIndexBuildAfterFirstPage(t, buildCtx, store, func(ctx context.Context) error {
		return store.CreateIndex(ctx, fixtureIndex)
	})
	cancel()
	resume()
	if err := awaitApplyEvent(t, ctx, result, "canceled build to finish"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled build = %v", err)
	}
	closeIndexedTestStore(t, store)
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
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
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

	// Leave the durable state an interrupted rebuild has after its first page.
	interrupted := ready
	interrupted.Pending = indexGeneration{3}
	if err := store.writeIndexManifest(ctx, interrupted, false); err != nil {
		t.Fatal(err)
	}
	key, err := interrupted.index(interrupted.Pending).entryKey(indexEntryBody("pending"), "order-001")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.db.Put(key, nil); err != nil {
		t.Fatal(err)
	}
	closeIndexedTestStore(t, store)
	store = openIndexedTestStore(t, ctx, dir)
	service = document.NewService(store)
	if got := mustQuery(t, service, q).Documents[0].GetKey().GetId(); got != "order-001" {
		t.Fatalf("interrupted rebuild changed ready query: got %s", got)
	}
	if err := store.RebuildIndex(ctx, fixtureIndex.Collection, fixtureIndex.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Query(ctx, q, nil); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("rebuild did not invalidate the cursor: %v", err)
	}
	if indexCount(t, ctx, store.db, interrupted.index(interrupted.Pending)) != 0 || indexCount(t, ctx, store.db, ready.index(ready.Ready)) != 0 {
		t.Fatal("rebuild retained inactive generations")
	}
	q.PageToken = ""
	currentPage := mustQuery(t, service, q)
	current := currentPage.Documents[0]
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := store.Backup(ctx, backupDir); err != nil {
		t.Fatal(err)
	}
	restoredDir := filepath.Join(t.TempDir(), "restored")
	if err := (Options{}).Restore(ctx, backupDir, restoredDir); err != nil {
		t.Fatal(err)
	}
	restore := openIndexedTestStore(t, ctx, restoredDir)
	restored := mustQuery(t, document.NewService(restore), q).Documents[0]
	if !proto.Equal(restored, current) {
		t.Fatal("restored index points to a different document")
	}
	if err := store.DropIndex(ctx, fixtureIndex.Collection, fixtureIndex.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Query(ctx, q, nil); !errors.Is(err, document.ErrIndexNotReady) {
		t.Fatalf("dropped index remains ready: %v", err)
	}
	lower, upper := tarp.PrefixRange(indexNameKey(indexEntryPrefix, fixtureIndex.Collection, fixtureIndex.Name))
	for key, err := range store.db.KeysRange(ctx, lower, upper) {
		t.Fatalf("dropped index retains key %x: %v", key, err)
	}
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	q.PageToken = currentPage.NextToken
	if _, err := document.NewService(store).Query(ctx, q, nil); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("drop and recreate did not invalidate the cursor: %v", err)
	}
}

func TestOnlineIndexBuildTracksForegroundChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	const body = `{"status":"pending","created":0}`
	const updated = `{"status":"done","created":0}`
	for offset := 0; offset <= indexBatchSize; offset += document.MaxOperations {
		var ops []document.Operation
		for i := offset; i < min(offset+document.MaxOperations, indexBatchSize+1); i++ {
			ops = append(ops, document.Operation{Key: fixtureKey(fmt.Sprintf("order-%03d", i)), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(body)})
		}
		mustApply(t, service, ops...)
	}
	resume, result := pauseIndexBuildAfterFirstPage(t, ctx, store, func(ctx context.Context) error {
		return store.CreateIndex(ctx, fixtureIndex)
	})
	if len(store.AdminListIndexes("", "", "", 1)) != 0 {
		t.Fatal("pending generation appeared in the ready index list")
	}
	if err := store.DropIndex(ctx, fixtureIndex.Collection, fixtureIndex.Name); !errors.Is(err, admin.ErrBusy) {
		t.Fatalf("overlapping index job = %v, want busy", err)
	}

	beforeCursor, err := service.Get(ctx, fixtureKey("order-000"))
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := service.Get(ctx, fixtureKey("order-001"))
	if err != nil {
		t.Fatal(err)
	}
	oversized := fmt.Sprintf(`{"status":%q,"created":0}`, strings.Repeat("x", document.MaxIndexStringBytes+1))
	// A rejected batch cannot invalidate an otherwise valid in-progress index.
	stale := readDocumentTime(t, beforeCursor.GetUpdateTime()) - 1
	if _, err := service.Apply(ctx, []document.Operation{
		{Key: fixtureKey("invalid"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(oversized)},
		{Key: document.KeyFromProto(beforeCursor.GetKey()), Kind: document.Check, Precondition: matchingUpdateTime(stale)},
	}); !errors.Is(err, document.ErrConflict) {
		t.Fatalf("rejected foreground write = %v", err)
	}
	mustApply(t, service, replaceDocument(t, beforeCursor, updated),
		document.Operation{Key: document.KeyFromProto(deleted.GetKey()), Kind: document.Delete, Precondition: matchingUpdateTime(readDocumentTime(t, deleted.GetUpdateTime()))},
		document.Operation{Key: fixtureKey("first"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(updated)},
		document.Operation{Key: fixtureKey("zzz"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(updated)},
	)
	resume()
	if err := awaitApplyEvent(t, ctx, result, "online create to finish"); err != nil {
		t.Fatal(err)
	}
	requireIndexedIDs(t, service, queryStatus("done"), "first", "order-000", "zzz")
	q := queryStatus("pending")
	q.PageSize = document.MaxPageSize
	page := mustQuery(t, service, q)
	if len(page.Documents) != document.MaxPageSize || page.NextToken == "" || page.Documents[0].GetKey().GetId() != "order-002" {
		t.Fatalf("pending query after online create returned %d documents in the first page", len(page.Documents))
	}
	m, err := readIndexManifest(ctx, store.db, fixtureIndex.Collection, fixtureIndex.Name)
	if err != nil {
		t.Fatal(err)
	}
	if got := indexCount(t, ctx, store.db, m.index(m.Ready)); got != indexBatchSize+2 {
		t.Fatalf("published index has %d entries, want %d", got, indexBatchSize+2)
	}

	// A snapshot selected before rebuild survives removal of its generation.
	old, snapshot, err := store.indexSnapshot(ctx, fixtureIndex.Collection, fixtureIndex.Name, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	entry, err := old.entryKey(indexEntryBody("done"), "first")
	if err != nil {
		t.Fatal(err)
	}
	resume, result = pauseIndexBuildAfterFirstPage(t, ctx, store, func(ctx context.Context) error {
		return store.RebuildIndex(ctx, fixtureIndex.Collection, fixtureIndex.Name)
	})
	doc, err := service.Get(ctx, fixtureKey("first"))
	if err != nil {
		t.Fatal(err)
	}
	mustApply(t, service, replaceDocument(t, doc, body))
	requireIndexedIDs(t, service, queryStatus("done"), "order-000", "zzz")
	resume()
	if err := awaitApplyEvent(t, ctx, result, "online rebuild to finish"); err != nil {
		t.Fatal(err)
	}
	requireIndexedIDs(t, service, queryStatus("done"), "order-000", "zzz")
	if count := indexCount(t, ctx, store.db, old); count != 0 {
		t.Fatalf("live retired generation contains %d entries", count)
	}
	// Index entries store only their keys. A typed snapshot can inspect
	// those keys without attempting to decode their empty values.
	found := false
	for _, err := range snapshot.KeysRange(ctx, entry, append(slices.Clone(entry), 0)) {
		if err != nil {
			t.Fatal(err)
		}
		found = true
		break
	}
	if !found {
		t.Fatal("in-flight query lost its old generation")
	}
}

func TestOnlineCreateAllowsWritesIncompatibleWithPendingDefinition(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, filepath.Join(t.TempDir(), "db"))
	service := document.NewService(store)
	for offset := 0; offset < indexBatchSize; offset += document.MaxOperations {
		var ops []document.Operation
		for i := offset; i < min(offset+document.MaxOperations, indexBatchSize); i++ {
			ops = append(ops, document.Operation{Key: fixtureKey(fmt.Sprintf("order-%03d", i)), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(`{"status":"pending","created":0}`)})
		}
		mustApply(t, service, ops...)
	}
	resume, result := pauseIndexBuildAfterFirstPage(t, ctx, store, func(ctx context.Context) error {
		return store.CreateIndex(ctx, fixtureIndex)
	})
	body := fmt.Sprintf(`{"status":%q,"created":0}`, strings.Repeat("x", document.MaxIndexStringBytes+1))
	key := fixtureKey("first")
	updateTime := *mustApply(t, service, document.Operation{Key: key, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(body)})
	resume()
	if err := awaitApplyEvent(t, ctx, result, "incompatible online create to finish"); !errors.Is(err, admin.ErrIndexIncompatible) {
		t.Fatalf("build with incompatible write = %v", err)
	}
	if doc, err := service.Get(ctx, key); err != nil || !proto.Equal(doc.GetUpdateTime(), updateTime.Proto()) || !proto.Equal(documenttest.Fields(doc), documenttest.Object(body)) {
		t.Fatalf("online build changed a foreground write: %v, %v", doc, err)
	}
	lower, upper := tarp.PrefixRange(indexNameKey(indexEntryPrefix, fixtureIndex.Collection, fixtureIndex.Name))
	for key, err := range store.db.KeysRange(ctx, lower, upper) {
		t.Fatalf("failed online build left entry %x: %v", key, err)
	}
	mustApply(t, service, document.Operation{Key: key, Kind: document.Delete, Precondition: matchingUpdateTime(updateTime)})
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatalf("retry after repairing incompatible write = %v", err)
	}
}

func TestCommittedIndexPublicationSurvivesFencedHandle(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	service := document.NewService(store)
	mustApply(t, service, document.Operation{
		Key: fixtureKey("first"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(`{"status":"pending","created":0}`),
	})
	var commits int
	store.apply = func(batch *tarp.WriteBatch) error {
		if err := store.db.Apply(batch); err != nil {
			return err
		}
		commits++
		if commits == 3 {
			return &tarp.OpError{Operation: "apply", Outcome: tarp.Committed, Err: errors.New("publication interrupted")}
		}
		return nil
	}
	if err := store.CreateIndex(ctx, fixtureIndex); !errors.Is(err, admin.ErrCommitted) || !store.Fenced() {
		t.Fatalf("committed index job = %v, fenced = %v", err, store.Fenced())
	}
	if commits != 3 {
		t.Fatalf("committed index job ran %d writes after losing publication", commits)
	}
	closeIndexedTestStore(t, store)
	reopened := openIndexedTestStore(t, ctx, dir)
	requireIndexedIDs(t, document.NewService(reopened), queryStatus("pending"), "first")
}

func TestIndexDropReportsCommittedWhenCleanupOutcomeIsUnknown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, t.TempDir())
	service := document.NewService(store)
	mustApply(t, service, document.Operation{
		Key: fixtureKey("first"), Kind: document.Put,
		Body: documenttest.Object(`{"status":"pending","created":0}`),
	})
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	var commits int
	store.apply = func(batch *tarp.WriteBatch) error {
		commits++
		if commits == 2 {
			return &tarp.OpError{Operation: "apply", Outcome: tarp.Unknown, Err: errors.New("generation cleanup interrupted")}
		}
		return store.db.Apply(batch)
	}
	manager, err := admin.Open(t.TempDir(), store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
	})
	const actor = "spiffe://flashlight/operator"
	operation, err := manager.StartIndex(ctx, admin.KindDropIndex, "drop", document.IndexDefinition{
		Collection: fixtureIndex.Collection, Name: fixtureIndex.Name,
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for operation.State == admin.StateRunning {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
		operation, err = manager.Get(ctx, operation.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if operation.State != admin.StateFailed || operation.ErrorCode != "committed_with_error" || !store.Fenced() {
		t.Fatalf("published drop result = %+v, fenced = %t", operation, store.Fenced())
	}
	if _, err := manager.Start(ctx, admin.KindCompaction, "next", "", actor); !errors.Is(err, admin.ErrUnavailable) {
		t.Fatalf("maintenance after uncertain cleanup: %v", err)
	}
	manifest, err := readIndexManifest(ctx, store.db, fixtureIndex.Collection, fixtureIndex.Name)
	if err != nil || manifest.Ready != (indexGeneration{}) || manifest.Retired == (indexGeneration{}) {
		t.Fatalf("expected durable drop with retained cleanup state, got %+v, %v", manifest, err)
	}
}

func pauseIndexBuildAfterFirstPage(t *testing.T, ctx context.Context, store *Store, build func(context.Context) error) (func(), <-chan error) {
	t.Helper()
	firstPage := make(chan struct{})
	continueBuild := make(chan struct{})
	resume := sync.OnceFunc(func() { close(continueBuild) })
	var committedPage atomic.Bool
	var commits int
	apply := store.apply
	store.apply = func(batch *tarp.WriteBatch) error {
		err := apply(batch)
		commits++
		if commits == 2 && err == nil {
			committedPage.Store(true)
		}
		return err
	}
	pausedContext := notifyingApplyContext{Context: ctx, notify: func() {
		if committedPage.CompareAndSwap(true, false) {
			close(firstPage)
			select {
			case <-continueBuild:
			case <-ctx.Done():
			}
		}
	}}
	result := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		err := build(pausedContext)
		store.apply = apply
		result <- err
	}()
	t.Cleanup(func() {
		resume()
		<-finished
	})
	select {
	case <-firstPage:
	case err := <-result:
		t.Fatalf("build finished before the first-page barrier: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return resume, result
}

func TestIndexedApplyAtomicTransitions(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(store)
	first := document.Operation{Key: fixtureKey("first"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(`{"status":"pending","created":2}`)}
	second := document.Operation{Key: fixtureKey("second"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(`{"status":"pending"}`)}
	batchUpdateTime := *mustApply(t, service, first, second)
	requireIndexedIDs(t, service, queryStatus("pending"), "first")

	stale := batchUpdateTime
	stale--
	outside := document.Operation{Key: document.Key{Collection: "another", ID: "rollback"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object("{}")}
	move := document.Operation{Key: first.Key, Kind: document.Put, Precondition: matchingUpdateTime(stale), Body: documenttest.Object(`{"status":"done","created":2}`)}
	if _, err := service.Apply(ctx, []document.Operation{outside, move}); !errors.Is(err, document.ErrConflict) {
		t.Fatalf("stale Apply error = %v", err)
	}
	if _, err := service.Get(ctx, outside.Key); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("stale Apply inserted another document: %v", err)
	}
	requireIndexedIDs(t, service, queryStatus("pending"), "first")
	requireIndexedIDs(t, service, queryStatus("done"))

	move.Precondition = matchingUpdateTime(batchUpdateTime)
	future := document.Operation{Key: second.Key, Kind: document.Put, Precondition: matchingUpdateTime(batchUpdateTime),
		Body: documenttest.Object(fmt.Sprintf(`{"status":%q,"created":1}`, strings.Repeat("x", document.MaxIndexStringBytes+1)))}
	if _, err := service.Apply(ctx, []document.Operation{move, future}); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("oversized Apply error = %v", err)
	}
	requireIndexedIDs(t, service, queryStatus("pending"), "first")
	requireIndexedIDs(t, service, queryStatus("done"))

	future.Body = documenttest.Object(`{"status":"pending","created":1}`)
	batchUpdateTime = *mustApply(t, service, move, future)
	requireIndexedIDs(t, service, queryStatus("pending"), "second")
	requireIndexedIDs(t, service, queryStatus("done"), "first")

	future.Precondition = matchingUpdateTime(batchUpdateTime)
	future.Body = documenttest.Object(`{"status":"pending","created":9}`)
	future.Precondition = matchingUpdateTime(*mustApply(t, service, future))
	byCreated := queryStatus("pending")
	byCreated.EqualPrefix = append(byCreated.EqualPrefix, document.Scalar{Type: document.Int64Field, Int64: 1})
	requireIndexedIDs(t, service, byCreated)
	byCreated.EqualPrefix[1].Int64 = 9
	requireIndexedIDs(t, service, byCreated, "second")

	future.Body = documenttest.Object(`{"status":"pending","created":null}`)
	mustApply(t, service, document.Operation{Key: first.Key, Kind: document.Delete, Precondition: matchingUpdateTime(batchUpdateTime)}, future)
	requireIndexedIDs(t, service, queryStatus("pending"))
	requireIndexedIDs(t, service, queryStatus("done"))
}

func TestIndexedQueryReadsOneSnapshot(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(store)
	key := fixtureKey("racer")
	pending, done := `{"status":"pending","created":1}`, `{"status":"done","created":1}`
	updateTime := *mustApply(t, service, document.Operation{Key: key, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(pending)})
	doneWrites := make(chan error, 1)
	go func() {
		for i := range 30 {
			body := done
			if i%2 == 1 {
				body = pending
			}
			nextUpdateTime, err := service.Apply(ctx, []document.Operation{{Key: key, Kind: document.Put, Precondition: matchingUpdateTime(updateTime), Body: documenttest.Object(body)}})
			if err != nil {
				doneWrites <- err
				return
			}
			updateTime = *nextUpdateTime
		}
		doneWrites <- nil
	}()
	for range 100 {
		page := mustQuery(t, service, queryStatus("pending"))
		if len(page.Documents) > 1 || (len(page.Documents) == 1 && !proto.Equal(documenttest.Fields(page.Documents[0]), documenttest.Object(pending))) {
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

func mustApply(t testing.TB, service *document.Service, ops ...document.Operation) *document.UpdateTime {
	t.Helper()
	updateTime, err := service.Apply(t.Context(), ops)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if op.Kind == document.Put && updateTime == nil {
			t.Fatal("successful Apply with Put did not return an update time")
		}
	}
	return updateTime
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
		got = append(got, doc.GetKey().GetId())
	}
	if !slices.Equal(got, want) || page.NextToken != "" {
		t.Fatalf("Query(%v) = %v, want %v", q.EqualPrefix, got, want)
	}
}

func replaceDocument(t testing.TB, doc *document.Document, body string) document.Operation {
	t.Helper()
	return document.Operation{
		Key:          document.KeyFromProto(doc.GetKey()),
		Kind:         document.Put,
		Precondition: matchingUpdateTime(readDocumentTime(t, doc.GetUpdateTime())),
		Body:         documenttest.Object(body),
	}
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

func TestStoredOverlappingIndexCanReopenAndDrop(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	definition := document.IndexDefinition{
		Collection: "orders", Name: "by_customer",
		Fields: []document.IndexField{
			{Path: []string{"customer"}, Type: document.StringField},
			{Path: []string{"customer", "country"}, Type: document.StringField},
		},
	}
	if err := store.CreateIndex(ctx, definition); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("new overlapping index: %v", err)
	}
	manifest := indexManifest{Version: indexManifestVersion, Definition: definition, Ready: indexGeneration{1}}
	if err := store.writeIndexManifest(ctx, manifest, false); err != nil {
		t.Fatal(err)
	}
	closeIndexedTestStore(t, store)

	indexes, err := (Options{}).ListIndexes(ctx, dir)
	if err != nil || len(indexes) != 1 || indexes[0].Name != definition.Name {
		t.Fatalf("offline index catalog: %v, %v", indexes, err)
	}
	store = openIndexedTestStore(t, ctx, dir)
	service := document.NewService(store)
	mustApply(t, service, document.Operation{
		Key: fixtureKey("without-index-entry"), Kind: document.Put,
		Body: documenttest.Object(`{"customer":{"country":"JP"}}`),
	})
	query := document.Query{
		Collection: definition.Collection, Index: definition.Name,
		EqualPrefix: []document.Scalar{{Type: document.StringField, String: "JP"}},
	}
	requireIndexedIDs(t, service, query)
	if err := store.RebuildIndex(ctx, definition.Collection, definition.Name); !errors.Is(err, admin.ErrIndexIncompatible) {
		t.Fatalf("rebuild overlapping index: %v", err)
	}
	if err := store.DropIndex(ctx, definition.Collection, definition.Name); err != nil {
		t.Fatalf("drop overlapping index: %v", err)
	}
	definition.Fields = definition.Fields[1:]
	if err := store.CreateIndex(ctx, definition); err != nil {
		t.Fatalf("create replacement index: %v", err)
	}
	requireIndexedIDs(t, service, query, "without-index-entry")
}

func TestIndexCatalogLimitsAndUnsupportedFormat(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	def := fixtureIndex
	def.Fields = []document.IndexField{def.Fields[0], def.Fields[0]}
	if err := store.CreateIndex(ctx, def); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("repeated index field = %v", err)
	}
	def.Fields = []document.IndexField{{Path: []string{strings.Repeat("x", document.MaxFieldPathBytes+1)}, Type: document.StringField}}
	if err := store.CreateIndex(ctx, def); !errors.Is(err, document.ErrResourceLimit) {
		t.Fatalf("oversized index path = %v", err)
	}
	def = fixtureIndex
	for i := range document.MaxIndexes {
		def.Name = fmt.Sprintf("index-%d", i)
		if err := store.CreateIndex(ctx, def); err != nil {
			t.Fatal(err)
		}
	}
	def.Name = "excess"
	if err := store.CreateIndex(ctx, def); !errors.Is(err, admin.ErrIndexLimit) {
		t.Fatalf("excess index = %v", err)
	}
	if err := store.db.Put(indexMetadataKey(def.Collection, def.Name), []byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	// The physical backup remains valid for Tarp, but Flashlight cannot use it.
	backupDir := filepath.Join(t.TempDir(), "backup")
	if err := store.Backup(ctx, backupDir); err != nil {
		t.Fatal(err)
	}
	closeIndexedTestStore(t, store)
	if reopened, err := (Options{}).OpenExistingWithObserver(ctx, dir, nil); err == nil {
		closeIndexedTestStore(t, reopened)
		t.Fatal("unsupported index metadata opened for writes")
	}
	if _, err := (Options{}).ListIndexes(ctx, dir); err == nil {
		t.Fatal("unsupported index metadata opened for inspection")
	}
	db, err := tarp.OpenExisting(ctx, dir, Options{}.tarpOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(indexMetadataKey(def.Collection, "index-0")); err != nil {
		t.Fatalf("unsupported metadata modified an existing index: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restoredDir := filepath.Join(t.TempDir(), "restored")
	if err := (Options{}).Restore(ctx, backupDir, restoredDir); err == nil || !strings.Contains(err.Error(), "unsupported index metadata version") {
		t.Fatalf("Restore reported success for an unsupported catalog: %v", err)
	}
}
