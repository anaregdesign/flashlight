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
	first := queueTestPut(t, store, "a", "new", 0)
	second := queueTestPut(t, store, "b", "new", 1)
	third := queueTestPut(t, store, "a", "shipped", 2)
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

func TestApplyGroupHandlesDefiniteAndUnknownCommitOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		outcome tarp.Outcome
		cause   error
		want    error
		sizes   []int
	}{
		{name: "definite capacity rejection retries separately", outcome: tarp.NotApplied, cause: tarp.ErrNoSpace, sizes: []int{3, 2, 2}},
		{name: "filesystem full is returned to the group", outcome: tarp.NotApplied, cause: syscall.ENOSPC, want: document.ErrUnavailable, sizes: []int{3}},
		{name: "unknown outcome fences all participants", outcome: tarp.Unknown, cause: tarp.ErrNoSpace, want: document.ErrUnknownCommit, sizes: []int{3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openIndexedTestStore(t, t.Context(), t.TempDir())
			batches := make(chan int, 3)
			store.apply = func(batch *tarp.WriteBatch) error {
				batches <- batch.Len()
				if batch.Len() == 3 {
					return &tarp.OpError{Operation: "apply", Outcome: tc.outcome, Err: tc.cause}
				}
				return store.db.Apply(batch)
			}
			release := holdApplyGate(t, store)
			first := queueTestPut(t, store, "a", "new", 0)
			second := queueTestPut(t, store, "b", "new", 1)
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
			if !slices.Equal(sizes, tc.sizes) || store.Fenced() != (tc.outcome == tarp.Unknown) {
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

func queueTestPut(t *testing.T, store *Store, id, status string, pending int) <-chan applyResult {
	t.Helper()
	done := make(chan applyResult, 1)
	go func() {
		updateTime, err := store.Apply(t.Context(), []document.Operation{{
			Key: fixtureKey(id), Kind: document.Put, Body: indexEntryBody(status),
		}})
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
