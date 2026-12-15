package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	cluster "github.com/anaregdesign/hitch/pb/hitch/cluster/v1"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestPipelineReconnectAndPartialProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		page := f.page
		// Pause the first Apply until two further ranges have been received.
		entered, resume := make(chan struct{}), make(chan struct{})
		var calls int
		s.space = hookedSpace{Keyspace: f.Space, apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
			calls++
			if calls == 1 {
				close(entered)
				<-resume
			}
			return f.Space.Apply(ctx, req)
		}}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f.receive = func() (*hitch.Delivery, error) {
			if f.receives == 2 {
				<-entered
			}
			// Reconnect while the ACK is outstanding replays 0 and 1.
			seq := []int{0, 0, 1, 1, 2}
			if f.receives > len(seq) {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			i := seq[f.receives-1]
			return &hitch.Delivery{NextOffset: 0, EndOffset: 3, AckToken: bytes.Repeat([]byte{byte(i + 1)}, 32),
				Events: []*cluster.TopicEvent{{Offset: uint64(i), EventId: bytes.Repeat([]byte{byte(i + 1)}, 32), Publication: page.Events[0].Publication}}}, nil
		}
		var tokens []int
		f.ackMany = func(ts [][]byte) (uint64, error) {
			if len(tokens) == 0 && len(ts) != 1 {
				return 0, errors.New("first Apply must precede later ranges")
			}
			if len(tokens) > 0 && len(ts) != 2 {
				return 0, errors.New("did not group ready ranges")
			}
			for _, token := range ts {
				tokens = append(tokens, int(token[0]))
			}
			if len(tokens) == 3 {
				cancel()
			}
			return uint64(len(tokens)), nil
		}
		done := make(chan error, 1)
		go func() { done <- s.RunProjection(ctx, sub) }()
		<-entered
		synctest.Wait()
		close(resume)
		if err := <-done; err != nil || !slices.Equal(tokens, []int{1, 2, 3}) || calls != 2 {
			t.Fatalf("tokens %v calls %d err %v", tokens, calls, err)
		}
		checkProjection(t, s, "open", 1)
	})
}

func TestProjectionFencesAndCredits(t *testing.T) {
	f, s, sub := feedFixture(t)
	state, _ := f.Inspect(t.Context(), hitch.Subscription{})
	f.state = state
	for _, policy := range []*cluster.SubscriptionPolicy{
		{Protected: false}, {Protected: true, MaxNacks: 1}, {Protected: true, KeyPrefix: CollectionPrefix("orders")}, {Protected: true, Kind: cluster.EventKind_EVENT_KIND_DELETE},
	} {
		state.Policy = policy
		if err := s.RunProjection(t.Context(), sub); !errors.Is(err, document.ErrChangeFeedNotReady) {
			t.Fatal(err)
		}
	}
	state.Policy = &cluster.SubscriptionPolicy{Protected: true}
	state.Generation = 3
	state.Assignment = &cluster.Assignment{Consumer: sub.Consumer}
	sub.ClusterIncarnation = "cluster"
	sub.Generation = 1
	if _, _, _, err := s.openStream(t.Context(), sub, nil, true); !errors.Is(err, document.ErrConflict) {
		t.Fatal(err)
	}
	if f.opens != 0 {
		t.Fatal("opened a stale subscription")
	}
	frame := projectionFrame{Delivery: document.Delivery{Token: []byte("a"), Changes: []document.Change{{Offset: 1}}}}
	var w projectionWave
	if err := w.add(frame, 0); !errors.Is(err, document.ErrConflict) {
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
	worker := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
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

func TestParallelBatchesJoinUnknownOutcomeBeforeRedelivery(t *testing.T) {
	space, s := projectionFixture(t)
	var keys []document.Key
	for i := range projectionEvents {
		a := putOrder(fmt.Sprint(i), "open", "")
		projectionWrite(t, s, a)
		keys = append(keys, a.Key)
	}
	var inflight atomic.Int32
	var lost atomic.Bool
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	worker := openFixture(t, hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *kv.ApplyRequest) (*kv.ApplyResponse, error) {
		if inflight.Add(1) == projectionConcurrency && lost.CompareAndSwap(false, true) {
			close(release)
			defer inflight.Add(-1)
			return nil, hitch.ErrUnknownCommit
		}
		defer inflight.Add(-1)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return space.Apply(ctx, req)
	}})
	if err := worker.projectKeys(ctx, slices.Clone(keys)); !errors.Is(err, document.ErrUnknownCommit) || inflight.Load() != 0 {
		t.Fatalf("pending Apply or missing unknown outcome: %v", err)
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
