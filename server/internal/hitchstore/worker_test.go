package hitchstore

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/governor"
	"github.com/anaregdesign/flashlight/server/internal/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestDeniedProjectionDataStopsWithoutAck(t *testing.T) {
	for _, failure := range []error{hitch.ErrPermissionDenied, hitch.ErrUnauthenticated, hitch.ErrInvalidArgument, errors.New("corrupt data")} {
		for _, stage := range []string{"BatchGetKeys", "Apply"} {
			t.Run(stage+"/"+failure.Error(), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f, s, sub := feedFixture(t)
					h := hookedSpace{Keyspace: f}
					if stage == "BatchGetKeys" {
						h.read = func(context.Context, [][]byte) ([]*hitch.BatchGetResult, error) { return nil, failure }
					} else {
						h.apply = func(context.Context, *hitch.ApplyRequest) (*hitch.ApplyResponse, error) { return nil, failure }
					}
					s.space = h
					ctx, cancel := context.WithTimeout(t.Context(), 26*time.Second)
					defer cancel()
					if err := s.RunProjection(ctx, sub); !errors.Is(err, failure) || f.opens != 1 || f.acks != 0 || s.gate.Snapshot().Running != 0 {
						t.Fatalf("error %v, opened %d, ACKs %d", err, f.opens, f.acks)
					}
				})
			})
		}
	}
}

func TestProjectionReopensOnTransientDataErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		f.onAck = cancel
		s.telemetry = operations.New()
		var runs []time.Time
		s.space = hookedSpace{Keyspace: f, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
			runs = append(runs, time.Now())
			switch len(runs) {
			case 1:
				return nil, hitch.ErrUnavailable
			case 2:
				return nil, hitch.ErrResourceExhausted
			case 3:
				return nil, context.DeadlineExceeded
			default:
				return f.Space.Apply(ctx, req)
			}
		}}
		if err := s.RunProjection(ctx, sub); err != nil || len(runs) != 4 || f.acks != 1 || f.opens != 4 {
			t.Fatalf("%v, runs %d, ACKs %d", err, len(runs), f.acks)
		}
		for i := 1; i < len(runs); i++ {
			base := time.Second << (i - 1)
			if delay := runs[i].Sub(runs[i-1]); delay < base/2 || delay >= base {
				t.Fatalf("delay %v outside jitter bound for %v", delay, base)
			}
		}
	})
}

func TestParallelVerdicts(t *testing.T) {
	for _, tc := range []struct{ a, b, want error }{
		{hitch.ErrPermissionDenied, hitch.ErrUnavailable, hitch.ErrPermissionDenied},
		{hitch.ErrUnavailable, hitch.ErrPermissionDenied, hitch.ErrPermissionDenied},
		{hitch.ErrUnknownCommit, hitch.ErrPermissionDenied, document.ErrUnknownCommit},
		{hitch.ErrUnavailable, context.Canceled, context.Canceled},
		{context.Canceled, hitch.ErrUnknownCommit, document.ErrUnknownCommit},
	} {
		space, s := projectionFixture(t)
		a, b := putOrder("a", "open", ""), putOrder("b", "open", "")
		projectionWrite(t, s, a, b)
		config := governor.DefaultConfig()
		config.BatchKeys = 1
		g, err := governor.New(t.Context(), config)
		if err != nil {
			t.Fatal(err)
		}
		s.ConfigureProjection(g, operations.New())
		s.space = hookedSpace{Keyspace: space, apply: func(_ context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
			if slices.Equal(req.Checks[0].Key, storageKey(a.Key)) {
				return nil, tc.a
			}
			return nil, tc.b
		}}
		if err := s.projectKeys(t.Context(), []document.Key{a.Key, b.Key}); !errors.Is(err, tc.want) || g.Snapshot().Running != 0 {
			t.Fatalf("joining %v and %v got %v, want %v", tc.a, tc.b, err, tc.want)
		}
	}
}

func TestProjectionPacesEveryGuardRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		space, s := projectionFixture(t)
		a := putOrder("a", "open", "")
		projectionWrite(t, s, a)
		cfg := governor.DefaultConfig()
		cfg.Concurrency, cfg.MinInterval = 1, 25*time.Millisecond
		g, err := governor.New(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		s.ConfigureProjection(g, operations.New())
		var starts []time.Time
		s.space = hookedSpace{Keyspace: space, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
			starts = append(starts, time.Now())
			if len(starts) < 3 {
				return nil, hitch.ErrTransactionConflict
			}
			return space.Apply(ctx, req)
		}}
		reconcile(t, s, a.Key)
		if len(starts) != 3 || starts[2].Sub(starts[1]) < cfg.MinInterval || starts[1].Sub(starts[0]) < cfg.MinInterval || !g.Snapshot().Contended {
			t.Fatalf("unpaced attempts %v", starts)
		}
	})
}

func TestProjectionReducesCreditWithBatch(t *testing.T) {
	_, s, sub := feedFixture(t)
	cfg := governor.DefaultConfig()
	cfg.BatchKeys = 1
	g, err := governor.New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.ConfigureProjection(g, nil)
	if s.projectionCredit() != 4 {
		t.Fatal("credit exceeds wave slots")
	}
	d := &hitch.Delivery{EndOffset: 5, Events: make([]*hitch.ClusterTopicEvent, 5)}
	if _, err := s.decodeDelivery(sub, d, false, true); err == nil {
		t.Fatal("accepted excess credit")
	}
}

func TestStaticProjectionPinsHistoryAcrossStreamAbort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		s.telemetry = operations.New()
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		f.receive = func() (*hitch.Delivery, error) {
			f.state, _ = f.Inspect(ctx, hitch.Subscription{})
			f.state.Incarnation = []byte("after-restore")
			return nil, connect.NewError(connect.CodeAborted, errors.New("stream aborted"))
		}
		if err := s.RunProjection(ctx, sub); !errors.Is(err, document.ErrChangeFeedNotReady) || f.opens != 1 || f.acks != 0 {
			t.Fatalf("unfenced reopen: error %v, opens %d, ACKs %d", err, f.opens, f.acks)
		}
	})
}

func TestProjectionStopsBeforeSubscribingToExpiredHistory(t *testing.T) {
	f, s, sub := feedFixture(t)
	f.state, _ = f.Inspect(t.Context(), hitch.Subscription{})
	f.state.OffsetExpired = true
	if err := s.RunProjection(t.Context(), sub); !errors.Is(err, document.ErrOffsetExpired) || f.opens != 0 {
		t.Fatalf("subscribed to expired history: %v", err)
	}
}

func TestChangedReadViewDiscardsAllObservations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, s, sub := feedFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		f.onAck = cancel
		reads, writes := 0, 0
		var first time.Time
		s.space = hookedSpace{Keyspace: f, read: func(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
			reads++
			switch reads {
			case 1:
				first = time.Now()
			case 2:
				// The primary and shadow were read, but counter validation lost
				// the read view. The next attempt must start at the primary.
				return nil, hitch.ErrReadViewChanged
			case 3:
				if keys[0][0] != documentPrefix || time.Since(first) < 10*time.Millisecond {
					t.Error("did not restart the guarded read under cooldown")
				}
			}
			return f.Space.BatchGetKeys(ctx, keys)
		}, apply: func(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
			writes++
			return f.Space.Apply(ctx, req)
		}}
		if err := s.RunProjection(ctx, sub); err != nil || reads != 4 || writes != 1 || f.acks != 1 || f.opens != 1 {
			t.Fatalf("reads %d, writes %d, ACKs %d, streams %d, error %v", reads, writes, f.acks, f.opens, err)
		}
		checkProjection(t, s, "open", 1)
	})
}

func TestOnlyTypedReadConflictRetries(t *testing.T) {
	for _, err := range []error{hitch.ErrReadViewChanged, connect.NewError(connect.CodeAborted, errors.New("aborted"))} {
		if classify(projectionError(err)) != terminal {
			t.Fatalf("retryable outside BatchGetKeys: %v", err)
		}
	}
}
