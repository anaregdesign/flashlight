package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"testing"

	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestProjectionFencesAndCredits(t *testing.T) {
	f, s, sub := feedFixture(t)
	state, _ := f.Inspect(t.Context(), hitch.Subscription{})
	f.state = state
	for _, policy := range []*hitch.ClusterSubscriptionPolicy{
		{Protected: false}, {Protected: true, MaxNacks: 1}, {Protected: true, KeyPrefix: CollectionPrefix("orders")}, {Protected: true, Kind: hitch.ClusterEventKind_EVENT_KIND_DELETE},
	} {
		state.Policy = policy
		if err := s.runProjection(t.Context(), sub); !errors.Is(err, document.ErrChangeFeedNotReady) {
			t.Fatal(err)
		}
	}
	state.Policy = &hitch.ClusterSubscriptionPolicy{Protected: true}
	state.Generation = 3
	state.Assignment = &hitch.ClusterAssignment{Consumer: sub.Consumer}
	if _, err := s.ProjectionTask(t.Context(), "test", sub, ""); !errors.Is(err, document.ErrChangeFeedNotReady) {
		t.Fatal(err)
	}
	if f.opens != 0 {
		t.Fatal("opened a stale subscription")
	}
	frame := projectionFrame{Delivery: document.Delivery{Token: []byte("a"), Changes: []document.Change{{Offset: 1}}}}
	var w projectionWave
	if err := w.add(frame, 0); classify(err) != terminal {
		t.Fatal("accepted gap")
	}
	frame.size = projectionBytes
	if err := w.add(frame, 1); err != nil {
		t.Fatal(err)
	}
	frame.Token = []byte("b")
	frame.Changes[0].Offset = 2
	if w.add(frame, 1) == nil {
		t.Fatal("exceeded shared credits")
	}
}

func TestBatchAggregatesCountersAndGuardsZeroDelta(t *testing.T) {
	space, s := projectionFixture(t)
	a, b, c := putOrder("a", "open", ""), putOrder("b", "open", ""), putOrder("c", "closed", "")
	projectionWrite(t, s, a, b, c)
	before := space.Attempts()
	if err := s.projectKeys(t.Context(), []document.Key{a.Key, b.Key, a.Key, c.Key}); err != nil {
		t.Fatal(err)
	}
	if space.Attempts() != before+1 {
		t.Fatal("expected one transaction")
	}
	checkProjection(t, s, "open", 2)
	checkProjection(t, s, "closed", 1)
	projectionWrite(t, s, putOrder("a", "closed", "new"), putOrder("c", "open", "new"))
	worker := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
		if len(req.Checks) != 6 {
			t.Errorf("missing guards: %d", len(req.Checks))
		}
		for _, m := range req.Mutations {
			if m.Key[0] == countPrefix {
				t.Error("rewrote a zero delta")
			}
		}
		return space.Apply(ctx, req)
	}})
	if err := worker.projectKeys(t.Context(), []document.Key{a.Key, c.Key}); err != nil {
		t.Fatal(err)
	}
	checkProjection(t, s, "open", 2)
	checkProjection(t, s, "closed", 1)
}

func TestSerialBatchesStopOnUnknownOutcomeBeforeRedelivery(t *testing.T) {
	space, s := projectionFixture(t)
	var keys []document.Key
	for i := range projectionEvents {
		a := putOrder(fmt.Sprint(i), "open", "")
		projectionWrite(t, s, a)
		keys = append(keys, a.Key)
	}
	calls := 0
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	worker := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
		calls++
		if calls == 2 {
			return nil, hitch.ErrUnknownCommit
		}
		return space.Apply(ctx, req)
	}})
	if err := worker.projectKeys(ctx, slices.Clone(keys)); !errors.Is(err, document.ErrUnknownCommit) || calls != 2 {
		t.Fatalf("attempts %d or missing unknown outcome: %v", calls, err)
	}
	if err := s.projectKeys(ctx, keys); err != nil {
		t.Fatal(err)
	}
	n, err := s.Count(ctx, tupleQuery("status", "open"))
	if err != nil || n != projectionEvents {
		t.Fatalf("count %d after redelivery: %v", n, err)
	}
}

func TestProjectionSubdividesAtHitchBudget(t *testing.T) {
	var extra []document.IndexDefinition
	for i := 1; i < document.MaxIndexes; i++ {
		extra = append(extra, projectionIndex(fmt.Sprint("by", i), "status"))
	}
	space, s := projectionFixture(t, extra...)
	var keys []document.Key
	for i := range projectionBatch {
		op := putOrder(fmt.Sprint(i), "open", "")
		projectionWrite(t, s, op)
		keys = append(keys, op.Key)
	}
	before := space.Attempts()
	if err := s.projectKeys(t.Context(), keys); err != nil {
		t.Fatal(err)
	}
	if space.Attempts()-before < 2 {
		t.Fatal("expected more than one guarded batch")
	}
	checkProjection(t, s, "open", len(keys))
}
