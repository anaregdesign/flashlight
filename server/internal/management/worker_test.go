package management

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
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
func (s *assignments) Inspect(_ context.Context, h hitch.Subscription) (*hitch.ClusterInspectResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := projectionState()
	st.Generation = s.generation
	st.Assignment = &hitch.ClusterAssignment{Revision: 5, Principal: "projector", Consumer: s.pod}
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
		go func() { done <- Supervise(ctx, s, s, hitch.Worker{Principal: "projector", Consumer: "one"}, nil) }()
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
	if err := Supervise(t.Context(), s, s, hitch.Worker{Principal: "projector", Consumer: "one"}, nil); !errors.Is(err, document.ErrUnknownCommit) || len(s.started) != 1 {
		t.Fatalf("expected one ambiguous commit, got %v", err)
	}
}

func TestSupervisorReportsAmbiguousCommitDuringShutdown(t *testing.T) {
	s := &assignments{pod: "one", generation: 9, started: make(chan document.Subscription, 1), stopped: make(chan uint32, 1),
		drainError: errors.Join(context.Canceled, document.ErrUnknownCommit)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Supervise(ctx, s, s, hitch.Worker{Principal: "projector", Consumer: "one"}, nil) }()
	<-s.started
	cancel()
	if err := <-done; !errors.Is(err, document.ErrUnknownCommit) {
		t.Fatalf("shutdown obscured unknown commit: %v", err)
	}
}

func TestSupervisorStopsOnAmbiguousCommitJoinedWithCancellation(t *testing.T) {
	s := &assignments{pod: "one", generation: 9, started: make(chan document.Subscription, 1),
		fail: errors.Join(context.Canceled, document.ErrUnknownCommit)}
	if err := Supervise(t.Context(), s, s, hitch.Worker{Principal: "projector", Consumer: "one"}, nil); !errors.Is(err, document.ErrUnknownCommit) || len(s.started) != 1 {
		t.Fatalf("expected one ambiguous commit: %v", err)
	}
}

// The controller mutates the fake only between settled synctest rounds.
// Each worker observes the same durable vector through its own inspector.
type observedAssignments struct{ admin *fakeAdmin }

func (s observedAssignments) Inspect(_ context.Context, sub hitch.Subscription) (*hitch.ClusterInspectResponse, error) {
	s.admin.mu.Lock()
	defer s.admin.mu.Unlock()
	return proto.CloneOf(s.admin.states[sub.Partition]), nil
}

func TestScaleOutHandsOffOnlyChangedWinner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &fakeAdmin{states: []*hitch.ClusterInspectResponse{projectionState(), projectionState()}}
		c := controller{admin: a, settings: settings()}
		members := []string{"a"}
		list := func(context.Context) ([]string, error) { return members, nil }
		if err := c.assign(t.Context(), list); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 2)
		workers := make([]*assignments, 2)
		for j, name := range []string{"a", "b"} {
			w := &assignments{started: make(chan document.Subscription, 4), stopped: make(chan uint32, 4)}
			workers[j] = w
			go func() {
				done <- Supervise(ctx, observedAssignments{a}, w, hitch.Worker{Principal: "projector", Consumer: name}, nil)
			}()
		}
		synctest.Wait()
		first, second := workers[0], workers[1]
		if len(first.started) != 2 || len(second.started) != 0 {
			t.Fatal("unexpected initial allocation")
		}
		members = []string{"a", "b"}
		if err := c.assign(t.Context(), list); err != nil {
			t.Fatal(err)
		}
		time.Sleep(13 * time.Second)
		synctest.Wait()
		if len(first.started) != 2 || len(first.stopped) != 1 || <-first.stopped != 1 || len(second.started) != 1 {
			t.Fatal("scale-out restarted a stable subscription or lost a partition")
		}
		if sub := <-second.started; sub.Partition != 1 || sub.Generation != 2 || sub.Consumer != "b" {
			t.Fatalf("incorrect replacement %+v", sub)
		}
		cancel()
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
	})
}

type drainingWorker struct {
	*assignments
	release chan struct{}
}

func (s *drainingWorker) RunProjection(ctx context.Context, sub document.Subscription) error {
	s.started <- sub
	<-ctx.Done()
	s.stopped <- sub.Partition
	<-s.release
	return ctx.Err()
}

func TestDrainRechecksImmediatelyInsteadOfReusingCachedGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &drainingWorker{assignments: &assignments{
			pod: "a", generation: 6, started: make(chan document.Subscription, 3), stopped: make(chan uint32, 3),
		}, release: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- Supervise(ctx, s, s, hitch.Worker{Principal: "projector", Consumer: "a"}, nil) }()
		synctest.Wait()
		if len(s.started) != 1 || (<-s.started).Generation != 6 {
			t.Fatal("missing original subscription")
		}
		s.mu.Lock()
		s.generation = 8
		s.mu.Unlock()
		time.Sleep(13 * time.Second)
		synctest.Wait()
		if len(s.stopped) != 1 || len(s.started) != 0 {
			t.Fatal("old subscription was not draining alone")
		}
		s.mu.Lock()
		s.generation = 10
		s.mu.Unlock()
		close(s.release)
		synctest.Wait()
		if len(s.started) != 1 || (<-s.started).Generation != 10 {
			t.Fatal("replacement did not re-inspect immediately on completion")
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

type unavailablePartition struct{ *assignments }

func (s unavailablePartition) Inspect(ctx context.Context, sub hitch.Subscription) (*hitch.ClusterInspectResponse, error) {
	if sub.Partition == 1 {
		return nil, context.DeadlineExceeded
	}
	return s.assignments.Inspect(ctx, sub)
}

func TestPartialWorkerScanCanRunItsObservedPartition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &assignments{pod: "a", generation: 9, started: make(chan document.Subscription, 2), stopped: make(chan uint32, 2)}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- Supervise(ctx, unavailablePartition{s}, s, hitch.Worker{Principal: "projector", Consumer: "a"}, nil)
		}()
		synctest.Wait()
		time.Sleep(13 * time.Second)
		synctest.Wait()
		if len(s.started) != 1 || (<-s.started).Partition != 0 || len(s.stopped) != 0 {
			t.Fatal("temporary failure displaced a healthy subscription")
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestUnchangedAssignmentCannotRetryFailedSubscription(t *testing.T) {
	s := &assignments{pod: "a", generation: 9, started: make(chan document.Subscription, 2), fail: document.ErrChangeFeedNotReady}
	err := Supervise(t.Context(), s, s, hitch.Worker{Principal: "projector", Consumer: "a"}, nil)
	if !errors.Is(err, document.ErrChangeFeedNotReady) || len(s.started) != 1 {
		t.Fatalf("expected permanent failure after ownership check, got %v", err)
	}
}
