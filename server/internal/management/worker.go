package management

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	cluster "github.com/anaregdesign/hitch/pb/hitch/cluster/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type inspector interface {
	Inspect(context.Context, hitch.Subscription) (*cluster.InspectResponse, error)
}

type projector interface {
	ProjectionFeed() (string, uint32)
	RunProjection(context.Context, document.Subscription) error
}

// Supervise uses the coordinator's Inspect permission. Each partition owns
// at most one goroutine running a pinned subscription. No local cursor is kept.
func Supervise(ctx context.Context, space inspector, store projector, worker hitch.Worker) (result error) {
	topic, n := store.ProjectionFeed()
	if topic == "" || n == 0 || n > 256 {
		return errors.New("managed worker needs an asynchronous projection feed")
	}
	var incarnation []byte
	type task struct {
		generation uint64
		cancel     context.CancelFunc
		done       chan error
	}
	active := make([]*task, n)
	var wg sync.WaitGroup
	var firstUnknown sync.Once
	var unknown error
	ctx, cancel := context.WithCancelCause(ctx)
	defer func() {
		cancel(nil)
		wg.Wait()
		// Parent cancellation can win the race with an ambiguous Apply.
		// Report uncertainty even when the partition was being reassigned.
		if unknown != nil {
			result = unknown
		} else if cause := context.Cause(ctx); result == nil && cause != context.Canceled {
			result = cause
		}
	}()
	for ctx.Err() == nil {
		for i, t := range active {
			if ctx.Err() != nil {
				return nil
			}
			h := hitch.Subscription{TopicID: topic, Group: document.ProjectionGroup, Partition: uint32(i), ClusterIncarnation: incarnation}
			s, err := space.Inspect(ctx, h)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				switch connect.CodeOf(err) {
				case connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeAborted:
					return fmt.Errorf("projection inspection fenced: %w", err)
				}
				slog.Warn("projection inspection failed", "partition", i, "error", err)
				continue
			}
			if err := checkProjection(s, worker.Principal, n); err != nil {
				return err
			}
			if incarnation != nil && !bytes.Equal(incarnation, s.Incarnation) {
				return errors.New("projection incarnation changed")
			}
			incarnation = s.Incarnation
			a := s.Assignment
			owned := a != nil && a.Consumer == worker.Consumer && a.Principal == worker.Principal
			if t != nil {
				stale := !owned || t.generation != s.Generation
				if stale {
					t.cancel()
				}
				select {
				case err := <-t.done:
					t.cancel()
					active[i] = nil
					if err != nil && !(stale && (errors.Is(err, document.ErrChangeFeedNotReady) || errors.Is(err, context.Canceled))) {
						return fmt.Errorf("projection partition %d: %w", i, err)
					}
				default:
					continue
				}
			}
			if !owned {
				continue
			}
			if s.Generation == 0 {
				return errors.New("missing managed generation")
			}
			sub := document.Subscription{Group: h.Group, Partition: h.Partition, Consumer: worker.Consumer,
				Generation: s.Generation, ClusterIncarnation: string(incarnation)}
			run, stop := context.WithCancel(ctx)
			current := &task{generation: s.Generation, cancel: stop, done: make(chan error, 1)}
			active[i] = current
			wg.Go(func() {
				err := store.RunProjection(run, sub)
				// A changed assignment may invalidate the stream before our next
				// observation. Other terminal failures must stop all work, even
				// if Inspect is unavailable. Never retry an ambiguous commit.
				if errors.Is(err, document.ErrUnknownCommit) {
					firstUnknown.Do(func() { unknown = fmt.Errorf("projection partition %d: %w", i, err) })
					cancel(unknown)
				} else if err != nil && !errors.Is(err, document.ErrChangeFeedNotReady) && !errors.Is(err, context.Canceled) {
					cancel(fmt.Errorf("projection partition %d: %w", i, err))
				}
				current.done <- err
			})
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(observationInterval):
		}
	}
	return nil
}
