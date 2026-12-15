package management

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	cluster "github.com/anaregdesign/hitch/pb/hitch/cluster/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type assignments struct {
	mu         sync.Mutex
	pod        string
	generation uint64
	started    chan document.Subscription
	stopped    chan uint32
	fail       error
	drainError error
}

func (s *assignments) ProjectionFeed() (string, uint32) { return "changes", 2 }
func (s *assignments) Inspect(_ context.Context, h hitch.Subscription) (*cluster.InspectResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := projectionState()
	st.Generation = s.generation
	st.Assignment = &cluster.Assignment{Revision: 5, Principal: "projector", Consumer: s.pod}
	if h.Partition == 1 {
		st.Assignment.Principal = "other"
	}
	return st, nil
}

func (s *assignments) RunProjection(ctx context.Context, sub document.Subscription) error {
	s.started <- sub
	if s.fail != nil {
		return s.fail
	}
	<-ctx.Done()
	s.stopped <- sub.Partition
	return s.drainError
}

func TestSupervisorPinsAndRelinquishesGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &assignments{pod: "one", generation: 9, started: make(chan document.Subscription, 8), stopped: make(chan uint32, 8)}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- Supervise(ctx, s, s, hitch.Worker{Principal: "projector", Consumer: "one"}) }()
		synctest.Wait()
		if len(s.started) != 1 {
			t.Fatalf("%d partitions started", len(s.started))
		}
		sub := <-s.started
		if sub.Partition != 0 || sub.ClusterIncarnation != "live" || sub.Generation != 9 || sub.Consumer != "one" {
			t.Fatalf("unfenced worker %+v", sub)
		}
		s.mu.Lock()
		s.pod, s.generation = "two", 10
		s.mu.Unlock()
		time.Sleep(2 * observationInterval)
		synctest.Wait()
		if len(s.stopped) != 1 || len(s.started) != 0 {
			t.Fatal("did not relinquish partition")
		}
		s.mu.Lock()
		s.pod, s.generation = "one", 11
		s.mu.Unlock()
		time.Sleep(2 * observationInterval)
		synctest.Wait()
		if len(s.started) != 1 || (<-s.started).Generation != 11 {
			t.Fatal("new generation was not started exactly once")
		}
		cancel()
		if err := <-done; err != nil || len(s.stopped) != 2 {
			t.Fatalf("shutdown: %v", err)
		}
	})
}

func TestSupervisorStopsOnUnknownCommit(t *testing.T) {
	s := &assignments{pod: "one", generation: 9, started: make(chan document.Subscription, 8), fail: document.ErrUnknownCommit}
	if err := Supervise(t.Context(), s, s, hitch.Worker{Principal: "projector", Consumer: "one"}); !errors.Is(err, document.ErrUnknownCommit) || len(s.started) != 1 {
		t.Fatalf("expected one ambiguous commit, got %v", err)
	}
}

func TestSupervisorReportsAmbiguousCommitDuringShutdown(t *testing.T) {
	s := &assignments{pod: "one", generation: 9, started: make(chan document.Subscription, 1), stopped: make(chan uint32, 1),
		drainError: errors.Join(context.Canceled, document.ErrUnknownCommit)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Supervise(ctx, s, s, hitch.Worker{Principal: "projector", Consumer: "one"}) }()
	<-s.started
	cancel()
	if err := <-done; !errors.Is(err, document.ErrUnknownCommit) {
		t.Fatalf("shutdown obscured unknown commit: %v", err)
	}
}

func TestSupervisorStopsOnAmbiguousCommitJoinedWithCancellation(t *testing.T) {
	s := &assignments{pod: "one", generation: 9, started: make(chan document.Subscription, 1),
		fail: errors.Join(context.Canceled, document.ErrUnknownCommit)}
	if err := Supervise(t.Context(), s, s, hitch.Worker{Principal: "projector", Consumer: "one"}); !errors.Is(err, document.ErrUnknownCommit) || len(s.started) != 1 {
		t.Fatalf("expected one ambiguous commit: %v", err)
	}
}
