package tarpstore

import (
	"context"
	"errors"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

func TestApplyGroupsDisjointWritesAndOrdersRepeatedKeys(t *testing.T) {
	store := openIndexedTestStore(t, t.Context(), t.TempDir())
	if err := store.CreateIndex(t.Context(), fixtureIndex); err != nil {
		t.Fatal(err)
	}
	batches := make(chan int, 3)
	store.apply = func(batch *tarp.WriteBatch) error {
		batches <- batch.Len()
		return store.db.Apply(batch)
	}

	release := holdApplyGate(t, store)
	first := queueTestApply(t, t.Context(), store, fixtureApplyPut("a", "new"), 0)
	second := queueTestApply(t, t.Context(), store, fixtureApplyPut("b", "new"), 1)
	third := queueTestApply(t, t.Context(), store, fixtureApplyPut("a", "shipped"), 2)
	release()

	// Two documents, two index additions, and one shared high-water record.
	for _, want := range []int{5, 4} {
		if got := awaitApplyEvent(t, t.Context(), batches, "Apply commit"); got != want {
			t.Fatalf("batch has %d records, want %d", got, want)
		}
	}
	times := make([]document.UpdateTime, 0, 3)
	for _, done := range []<-chan applyResult{first, second, third} {
		result := awaitApplyEvent(t, t.Context(), done, "Apply result")
		if result.err != nil || result.updateTime == nil {
			t.Fatalf("unexpected Apply result %+v", result)
		}
		times = append(times, *result.updateTime)
	}
	if !slices.IsSorted(times) || times[0] == times[1] || times[1] == times[2] {
		t.Fatalf("request timestamps do not follow queue order: %v", times)
	}
	for i, key := range []document.Key{fixtureKey("b"), fixtureKey("a")} {
		doc, err := store.Get(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		if got := document.UpdateTime(doc.GetUpdateTime().AsTime().UnixMicro()); got != times[i+1] {
			t.Errorf("document %v update time = %v, want %v", key, got, times[i+1])
		}
	}
	service := document.NewService(store)
	for _, status := range []string{"new", "shipped"} {
		if page := mustQuery(t, service, queryStatus(status)); len(page.Documents) != 1 {
			t.Fatalf("indexed %s Query matched %d documents", status, len(page.Documents))
		}
	}
}

func TestApplyGroupKeyKeepsOtherGuardsAndMultiOperationRequestsSeparate(t *testing.T) {
	put := fixtureApplyPut("a", "new")
	create := fixtureApplyCreate("a", "new")
	patch := create
	patch.UpdateMask = &document.FieldMask{}
	unguardedPatch := patch
	unguardedPatch.Precondition = nil
	exists := put
	exists.Precondition = &document.Precondition{Kind: document.ExistsCondition, Exists: true}
	revision := put
	revision.Precondition = matchingUpdateTime(0)
	deleteIfAbsent := create
	deleteIfAbsent.Kind = document.Delete
	deleteIfAbsent.Body = nil
	for _, tc := range []struct {
		name string
		ops  []document.Operation
		want document.Key
	}{
		{name: "unconditional Put", ops: []document.Operation{put}, want: put.Key},
		{name: "unconditional Patch", ops: []document.Operation{unguardedPatch}, want: put.Key},
		{name: "create", ops: []document.Operation{create}, want: create.Key},
		{name: "guarded Patch", ops: []document.Operation{patch}},
		{name: "exists", ops: []document.Operation{exists}},
		{name: "revision", ops: []document.Operation{revision}},
		{name: "Delete", ops: []document.Operation{deleteIfAbsent}},
		{name: "multiple operations", ops: []document.Operation{put, fixtureApplyCreate("b", "new")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := applyGroupKey(tc.ops); got != tc.want {
				t.Fatalf("group key = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCreateOnlyApplyGroupsDisjointKeysAndKeepsConflictsIndependent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, t.TempDir())
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(store)
	seedTime := *mustApply(t, service, fixtureApplyPut("exists", "shipped"))
	before := store.Stats().WriteCommits

	release := holdApplyGate(t, store)
	first := queueTestApply(t, ctx, store, fixtureApplyCreate("a", "new"), 0)
	existing := queueTestApply(t, ctx, store, fixtureApplyCreate("exists", "new"), 1)
	second := queueTestApply(t, ctx, store, fixtureApplyCreate("b", "new"), 2)
	duplicate := queueTestApply(t, ctx, store, fixtureApplyCreate("a", "shipped"), 3)
	release()

	var last = seedTime
	for _, result := range []struct {
		id   string
		done <-chan applyResult
	}{{"a", first}, {"b", second}} {
		created := awaitApplyEvent(t, ctx, result.done, "successful create")
		if created.err != nil || created.updateTime == nil || *created.updateTime <= last {
			t.Fatalf("create %s result = %+v after %v", result.id, created, last)
		}
		doc, err := store.Get(ctx, fixtureKey(result.id))
		if err != nil {
			t.Fatal(err)
		}
		if createTime, updateTime := readDocumentTime(t, doc.GetCreateTime()), readDocumentTime(t, doc.GetUpdateTime()); createTime != *created.updateTime || updateTime != *created.updateTime {
			t.Fatalf("create %s times = %v, %v, want %v", result.id, createTime, updateTime, *created.updateTime)
		}
		last = *created.updateTime
	}
	for _, done := range []<-chan applyResult{existing, duplicate} {
		result := awaitApplyEvent(t, ctx, done, "conflicting create")
		if !errors.Is(result.err, document.ErrAlreadyExists) || result.updateTime != nil {
			t.Fatalf("conflicting create result = %+v", result)
		}
	}
	if commits := store.Stats().WriteCommits - before; commits != 1 {
		t.Fatalf("successful creates published %d commits, want 1", commits)
	}
	if persisted, err := readLastUpdateTime(ctx, store.db); err != nil || persisted != last {
		t.Fatalf("durable high-water = %v, %v, want %v", persisted, err, last)
	}
	requireIndexedIDs(t, service, queryStatus("new"), "a", "b")
	requireIndexedIDs(t, service, queryStatus("shipped"), "exists")
}

func TestCreateOnlyApplyCanceledBeforeSubmissionDoesNotPublish(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, t.TempDir())
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	before := store.Stats()
	firstContext, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	now := store.now
	prepared := 0
	store.now = func() time.Time {
		prepared++
		if prepared == 2 {
			// The first create already has a plan, but the group has not submitted it.
			cancelFirst()
		}
		return now()
	}
	release := holdApplyGate(t, store)
	first := queueTestApply(t, firstContext, store, fixtureApplyCreate("a", "new"), 0)
	second := queueTestApply(t, ctx, store, fixtureApplyCreate("b", "new"), 1)
	release()

	if result := awaitApplyEvent(t, ctx, first, "canceled create"); !errors.Is(result.err, context.Canceled) || result.updateTime != nil {
		t.Fatalf("canceled create result = %+v", result)
	}
	if result := awaitApplyEvent(t, ctx, second, "successful peer create"); result.err != nil || result.updateTime == nil {
		t.Fatalf("peer create result = %+v", result)
	}
	if _, err := store.Get(ctx, fixtureKey("a")); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("canceled document Get = %v, want not found", err)
	}
	after := store.Stats()
	if after.WriteCommits-before.WriteCommits != 1 || after.WrittenRecords-before.WrittenRecords != 3 {
		t.Fatalf("expected one commit with a document, index entry, and high-water, got before=%+v after=%+v", before, after)
	}
	requireIndexedIDs(t, document.NewService(store), queryStatus("new"), "b")
}

func TestCreateOnlyAppliesKeepSeparateCommitsDuringIndexBuild(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, t.TempDir())
	service := document.NewService(store)
	mustApply(t, service, fixtureApplyPut("seed", "shipped"))
	resume, finished := pauseIndexBuildAfterFirstPage(t, ctx, store, func(ctx context.Context) error {
		return store.CreateIndex(ctx, fixtureIndex)
	})
	before := store.Stats()
	release := holdApplyGate(t, store)
	first := queueTestApply(t, ctx, store, fixtureApplyCreate("a", "new"), 0)
	second := queueTestApply(t, ctx, store, fixtureApplyCreate("z", "new"), 1)
	release()
	for _, done := range []<-chan applyResult{first, second} {
		if result := awaitApplyEvent(t, ctx, done, "create during index build"); result.err != nil || result.updateTime == nil {
			t.Fatalf("create during index build result = %+v", result)
		}
	}
	if after := store.Stats(); after.WriteCommits-before.WriteCommits != 2 || after.WrittenRecords-before.WrittenRecords != 6 {
		t.Fatalf("expected two separate foreground commits with three records each, got before=%+v after=%+v", before, after)
	}
	resume()
	if err := awaitApplyEvent(t, ctx, finished, "index build to publish"); err != nil {
		t.Fatal(err)
	}
	requireIndexedIDs(t, service, queryStatus("new"), "a", "z")
	requireIndexedIDs(t, service, queryStatus("shipped"), "seed")
}

func TestCreateOnlyApplyGroupHandlesCommitOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		outcome tarp.Outcome
		cause   error
		want    error
		sizes   []int
		fenced  bool
	}{
		{name: "definite capacity rejection retries separately", outcome: tarp.NotApplied, cause: tarp.ErrNoSpace, sizes: []int{3, 2, 2}},
		{name: "filesystem full is returned to the group", outcome: tarp.NotApplied, cause: syscall.ENOSPC, want: document.ErrUnavailable, sizes: []int{3}},
		{name: "unknown outcome fences all participants", outcome: tarp.Unknown, cause: tarp.ErrNoSpace, want: document.ErrUnknownCommit, sizes: []int{3}, fenced: true},
		{name: "known commit succeeds before fence", outcome: tarp.Committed, cause: tarp.ErrUnhealthy, sizes: []int{3}, fenced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openIndexedTestStore(t, t.Context(), t.TempDir())
			batches := make(chan int, 3)
			store.apply = func(batch *tarp.WriteBatch) error {
				batches <- batch.Len()
				if batch.Len() == 3 {
					if tc.outcome == tarp.Committed {
						if err := store.db.Apply(batch); err != nil {
							return err
						}
					}
					return &tarp.OpError{Operation: "apply", Outcome: tc.outcome, Err: tc.cause}
				}
				return store.db.Apply(batch)
			}
			release := holdApplyGate(t, store)
			first := queueTestApply(t, t.Context(), store, fixtureApplyCreate("a", "new"), 0)
			second := queueTestApply(t, t.Context(), store, fixtureApplyCreate("b", "new"), 1)
			release()

			for _, done := range []<-chan applyResult{first, second} {
				result := awaitApplyEvent(t, t.Context(), done, "Apply result")
				if !errors.Is(result.err, tc.want) || (result.updateTime == nil) != (tc.want != nil) {
					t.Fatalf("Apply result %+v, want error %v", result, tc.want)
				}
			}
			var sizes []int
			for len(batches) > 0 {
				sizes = append(sizes, <-batches)
			}
			if !slices.Equal(sizes, tc.sizes) || store.Fenced() != tc.fenced {
				t.Fatalf("batch sizes = %v, fenced = %v", sizes, store.Fenced())
			}
		})
	}
}

func holdApplyGate(t *testing.T, store *Store) func() {
	t.Helper()
	if err := store.acquireMutation(t.Context()); err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			store.releaseMutation()
			released = true
		}
	}
	t.Cleanup(release)
	return release
}

func fixtureApplyPut(id, status string) document.Operation {
	return document.Operation{Key: fixtureKey(id), Kind: document.Put, Body: indexEntryBody(status)}
}

func fixtureApplyCreate(id, status string) document.Operation {
	op := fixtureApplyPut(id, status)
	op.Precondition = missingDocumentCondition()
	return op
}

func queueTestApply(t *testing.T, callContext context.Context, store *Store, op document.Operation, pending int) <-chan applyResult {
	t.Helper()
	done := make(chan applyResult, 1)
	go func() {
		updateTime, err := store.Apply(callContext, []document.Operation{op})
		done <- applyResult{updateTime: updateTime, err: err}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		store.applyQueue.mu.Lock()
		queued := store.applyQueue.draining && len(store.applyQueue.pending) == pending
		store.applyQueue.mu.Unlock()
		if queued {
			return done
		}
		awaitApplyEvent(t, ctx, tick.C, "Apply request to queue")
	}
}
