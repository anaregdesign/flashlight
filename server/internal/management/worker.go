package management

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type inspector interface {
	Inspect(context.Context, hitch.Subscription) (*hitch.ClusterInspectResponse, error)
}

type projector interface {
	ProjectionFeed() (string, uint32)
	RunProjection(context.Context, document.Subscription) error
}

// An occupied slot stays occupied through cancellation. A nil cancel marks
// a joined subscription awaiting fresh inspection before replacement.
type task struct {
	generation uint64
	cancel     context.CancelFunc
	err        error
}

type completion struct {
	partition uint32
	err       error
}

type supervisor struct {
	worker      hitch.Worker
	space       inspector
	store       projector
	metrics     *operations.Metrics
	topic       string
	incarnation []byte
	active      []*task
	done        chan completion
	cancel      context.CancelCauseFunc
	wg          sync.WaitGroup
	unknownOnce sync.Once
	unknown     error
}

// Supervise uses the coordinator's Inspect permission. Each partition owns
// at most one goroutine running a pinned subscription. No local cursor is kept.
func Supervise(ctx context.Context, space inspector, store projector, worker hitch.Worker, m *operations.Metrics) (result error) {
	topic, n := store.ProjectionFeed()
	if topic == "" || n == 0 || n > 256 {
		return errors.New("managed worker needs an asynchronous projection feed")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	s := &supervisor{
		space: space, store: store, topic: topic, worker: worker, metrics: m, cancel: cancel,
		active: make([]*task, n), done: make(chan completion, n),
	}
	defer func() {
		cancel(nil)
		s.wg.Wait()
		// Parent cancellation can win the race with an ambiguous Apply.
		if s.unknown != nil {
			result = s.unknown
		} else if cause := context.Cause(ctx); result == nil && cause != context.Canceled {
			result = cause
		}
	}()
	all := partitions(n)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			// A targeted refresh never postpones a scheduled full scan.
			start := time.Now()
			err := s.refresh(ctx, all)
			m.Scan(start, err)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil && !temporary(err) {
				return err
			}
			timer.Reset(observationDelay())
		case finished := <-s.done:
			ids := []uint32{s.join(finished)}
			for len(s.done) > 0 {
				ids = append(ids, s.join(<-s.done))
			}
			if err := s.refresh(ctx, ids); ctx.Err() == nil && err != nil && !temporary(err) {
				return err
			}
		}
	}
	return nil
}

func (s *supervisor) join(finished completion) uint32 {
	t := s.active[finished.partition]
	t.cancel()
	t.cancel = nil
	t.err = finished.err
	return finished.partition
}

func (s *supervisor) refresh(ctx context.Context, ids []uint32) error {
	inspect := func(ctx context.Context, i uint32) (*hitch.ClusterInspectResponse, error) {
		return s.space.Inspect(ctx, hitch.Subscription{TopicID: s.topic, Group: document.ProjectionGroup, Partition: i, ClusterIncarnation: s.incarnation})
	}
	states, err := scan(ctx, ids, uint32(len(s.active)), s.worker.Principal, &s.incarnation, inspect, s.metrics)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if !temporary(err) {
			return err
		}
		s.metrics.Retry()
		slog.Warn("projection inspection deferred", "error", err)
	}
	for j, state := range states {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if state == nil {
			continue
		}
		i := ids[j]
		a := state.Assignment
		owned := a != nil && a.Consumer == s.worker.Consumer && a.Principal == s.worker.Principal
		if owned && state.Generation == 0 {
			return errors.New("missing managed generation")
		}
		if t := s.active[i]; t != nil {
			if t.cancel != nil {
				if !owned || t.generation != state.Generation {
					t.cancel()
				}
				continue
			}
			if owned && state.Generation <= t.generation {
				if t.err != nil {
					return fmt.Errorf("projection partition %d: %w", i, t.err)
				}
				return fmt.Errorf("projection partition %d exited without a generation change", i)
			}
			s.active[i] = nil
		}
		if owned {
			s.start(ctx, i, state.Generation)
		}
	}
	return err
}

func (s *supervisor) start(ctx context.Context, i uint32, generation uint64) {
	sub := document.Subscription{Group: document.ProjectionGroup, Partition: i, Consumer: s.worker.Consumer,
		Generation: generation, ClusterIncarnation: string(s.incarnation)}
	run, stop := context.WithCancel(ctx)
	s.active[i] = &task{generation: generation, cancel: stop}
	s.metrics.Owned(i, true)
	s.wg.Go(func() {
		err := s.store.RunProjection(run, sub)
		s.metrics.Owned(i, false)
		// A changed assignment may invalidate the stream before observation.
		// Stop immediately on other terminal errors, even during an Inspect.
		switch {
		case errors.Is(err, document.ErrUnknownCommit):
			s.unknownOnce.Do(func() { s.unknown = fmt.Errorf("projection partition %d: %w", i, err) })
			s.cancel(s.unknown)
		case err != nil && !errors.Is(err, document.ErrChangeFeedNotReady) && !errors.Is(err, context.Canceled):
			s.cancel(fmt.Errorf("projection partition %d: %w", i, err))
		}
		// The channel has one slot per partition. No replacement can begin
		// before the supervisor consumes this completion, even at shutdown.
		s.done <- completion{partition: i, err: err}
	})
}
