package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func TestProjectionSubdivisionYieldsControl(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var indexes []document.IndexDefinition
		for i := 1; i < document.MaxIndexes; i++ {
			indexes = append(indexes, projectionIndex(fmt.Sprint("by", i), "status"))
		}
		space, store := projectionFixture(t, indexes...)
		var keys []document.Key
		for i := range projectionBatch {
			op := putOrder(fmt.Sprint(i), "open", "")
			projectionWrite(t, store, op)
			keys = append(keys, op.Key)
		}
		settings := governor.DefaultConfig()
		settings.MinInterval = time.Second
		gate, err := governor.New(t.Context(), settings)
		if err != nil {
			t.Fatal(err)
		}
		store.ConfigureProjection(gate, nil)
		limits := workerpool.DefaultLimits()
		limits.Workers, limits.Controls = 1, 1
		pool, err := workerpool.New(limits)
		if err != nil {
			t.Fatal(err)
		}
		var once sync.Once
		observed := make(chan struct{})
		store.space = hookedSpace{Keyspace: space, read: func(ctx context.Context, keys [][]byte) ([]*hitch.BatchGetResult, error) {
			once.Do(func() {
				close(observed)
				_ = pool.Wake("peer")
			})
			return space.BatchGetKeys(ctx, keys)
		}}
		admission := gate.NewAdmission()
		defer admission.Cancel()
		var progress *projectionProgress
		completed := make(chan struct{})
		if err := pool.Register(workerpool.Task{ID: "projection", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			err := store.projectKeysWithProgress(ctx, keys, admission, &progress)
			var pending admissionPending
			if errors.As(err, &pending) {
				return workerpool.Result{Next: pending.next}
			}
			if err == nil {
				close(completed)
			}
			return workerpool.Result{Err: err}
		}}); err != nil {
			t.Fatal(err)
		}
		peerRan := make(chan struct{})
		if err := pool.Register(workerpool.Task{ID: "peer", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			select {
			case <-observed:
				return workerpool.WithWorker(ctx, func(context.Context) workerpool.Result {
					close(peerRan)
					return workerpool.Result{}
				})
			default:
				return workerpool.Result{Next: time.Now().Add(time.Hour)}
			}
		}}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		select {
		case <-peerRan:
		case <-time.After(500 * time.Millisecond):
			cancel()
			<-done
			t.Fatal("oversized projection held the Control while waiting for another admission")
		}
		select {
		case <-completed:
		case <-time.After(time.Minute):
			cancel()
			<-done
			t.Fatal("subdivided projection did not finish")
		}
		checkProjection(t, store, "open", len(keys))
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestHostedProjectionResumesBatchesBeforeACK(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(fmt.Sprint("managed=", managed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, store, sub := feedFixture(t)
				for i, id := range []string{"b", "c"} {
					projectionWrite(t, store, putOrder(id, "open", "payload"))
					f.page.Events = append(f.page.Events, &hitch.ClusterTopicEvent{
						EventId: bytes.Repeat([]byte{byte(i + 3)}, 32), Publication: f.last.Publications[0], Offset: f.page.EndOffset,
					})
					f.page.EndOffset++
				}
				setDeliveryCredit(f.page)
				f.projectionCredit = 8
				settings := governor.DefaultConfig()
				settings.BatchKeys, settings.MinInterval = 2, time.Second
				gate, err := governor.New(t.Context(), settings)
				if err != nil {
					t.Fatal(err)
				}
				store.ConfigureProjection(gate, nil)
				limits := workerpool.DefaultLimits()
				limits.Workers, limits.Controls, limits.Streams = 1, 1, 1
				pool, err := workerpool.New(limits)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if managed {
					jobCtx, cancelJob := context.WithCancelCause(ctx)
					defer cancelJob(nil)
					step := projectionStep{store: store, sub: sub}
					h, owned, err := step.inspect(ctx)
					if err != nil || !owned {
						t.Fatalf("inspect: owned=%v err=%v", owned, err)
					}
					var joined sync.WaitGroup
					joined.Add(1)
					job := projectionJob{ctx: jobCtx, cancel: cancelJob, joined: &joined, step: step, sub: h, frame: &hitch.MemberDelivery{Delivery: f.page}, admission: gate.NewAdmission()}
					projector := &ManagedProjection{steps: []projectionStep{step}, jobs: []projectionJob{job}}
					if err := pool.Register(projector.Tasks(pool)[1]); err != nil {
						t.Fatal(err)
					}
				} else {
					task, err := store.ProjectionTask(ctx, "test", sub, "")
					if err != nil {
						t.Fatal(err)
					}
					if err := pool.Register(task); err != nil {
						t.Fatal(err)
					}
				}
				var earlyACK bool
				var trace strings.Builder
				trace.WriteString("0\t3\tfalse\n")
				f.onApply = func() {
					count, err := store.Count(ctx, tupleQuery("status", "open"))
					if err != nil {
						t.Errorf("count projection: %v", err)
						return
					}
					fmt.Fprintf(&trace, "%d\t%d\t%t\n", count, 3-count, count == 3)
				}
				f.onAck = func() {
					count, err := store.Count(ctx, tupleQuery("status", "open"))
					earlyACK = err != nil || count != 3
					cancel()
				}
				done := make(chan error, 1)
				go func() { done <- pool.Run(ctx) }()
				<-pool.Started()
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(5 * time.Second):
					cancel()
					<-done
					t.Fatal("projection did not ACK its multi-batch delivery")
				}
				if f.acks != 1 || earlyACK {
					t.Fatalf("ACKs = %d, early = %v", f.acks, earlyACK)
				}
				expected, err := os.ReadFile("testdata/projection_batches.tsv")
				if err != nil {
					t.Fatal(err)
				}
				if trace.String() != string(expected) {
					t.Fatalf("batch trace:\n%s\nwant:\n%s", trace.String(), expected)
				}
				checkProjection(t, store, "open", 3)
			})
		})
	}
}

func TestProjectionBatchesResumeAfterAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, store := projectionFixture(t)
		var keys []document.Key
		for i := range 3 {
			op := putOrder(fmt.Sprint(i), "open", "")
			projectionWrite(t, store, op)
			keys = append(keys, op.Key)
		}

		settings := governor.DefaultConfig()
		settings.BatchKeys, settings.MinInterval = 2, time.Second
		gate, err := governor.New(t.Context(), settings)
		if err != nil {
			t.Fatal(err)
		}
		store.ConfigureProjection(gate, nil)
		pool, err := workerpool.New(workerpool.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		admission := gate.NewAdmission()
		defer admission.Cancel()
		var progress *projectionProgress
		completed := make(chan struct{})
		if err := pool.Register(workerpool.Task{ID: "projection", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			err := store.projectKeysWithProgress(ctx, keys, admission, &progress)
			var pending admissionPending
			if errors.As(err, &pending) {
				return workerpool.Result{Next: pending.next}
			}
			if err == nil {
				close(completed)
			}
			return workerpool.Result{Err: err}
		}}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		select {
		case <-completed:
		case <-time.After(5 * time.Second):
			cancel()
			<-done
			t.Fatal("second batch starved after the admission wait")
		}
		checkProjection(t, store, "open", len(keys))
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestManagedProjectionRechecksFenceBeforeResuming(t *testing.T) {
	for _, fault := range []string{"epoch", "unknown"} {
		t.Run(fault, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, store, sub := feedFixture(t)
				projectionWrite(t, store, putOrder("b", "open", "payload"))
				f.page.Events = append(f.page.Events, &hitch.ClusterTopicEvent{
					EventId: bytes.Repeat([]byte{3}, 32), Publication: f.last.Publications[0], Offset: f.page.EndOffset,
				})
				f.page.EndOffset++
				setDeliveryCredit(f.page)
				f.projectionCredit = 8
				f.state, _ = f.Inspect(t.Context(), hitch.Subscription{})
				settings := governor.DefaultConfig()
				settings.BatchKeys, settings.MinInterval = 1, time.Second
				gate, err := governor.New(t.Context(), settings)
				if err != nil {
					t.Fatal(err)
				}
				store.ConfigureProjection(gate, nil)
				pool, err := workerpool.New(workerpool.DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				jobCtx, cancelJob := context.WithCancelCause(ctx)
				defer cancelJob(nil)
				step := projectionStep{store: store, sub: sub}
				h, owned, err := step.inspect(ctx)
				if err != nil || !owned {
					t.Fatalf("inspect: owned=%v err=%v", owned, err)
				}
				var joined sync.WaitGroup
				joined.Add(1)
				job := projectionJob{ctx: jobCtx, cancel: cancelJob, joined: &joined, step: step, sub: h, frame: &hitch.MemberDelivery{Delivery: f.page}, admission: gate.NewAdmission()}
				projector := &ManagedProjection{steps: []projectionStep{step}, jobs: []projectionJob{job}}
				if err := pool.Register(projector.Tasks(pool)[1]); err != nil {
					t.Fatal(err)
				}
				applyStart := f.applied
				f.onApply = func() {
					if f.applied == applyStart+1 {
						if fault == "epoch" {
							f.state.Epoch++
						} else {
							f.unknownAt = f.applied + 1
						}
					}
				}
				done := make(chan error, 1)
				go func() { done <- pool.Run(ctx) }()
				<-pool.Started()
				select {
				case <-jobCtx.Done():
				case <-time.After(5 * time.Second):
					cancel()
					<-done
					t.Fatal("stale job did not stop")
				}
				cancel()
				if err := <-done; err != nil && (fault != "unknown" || !errors.Is(err, document.ErrUnknownCommit)) {
					t.Fatal(err)
				}
				wantApplies := 1
				if fault == "unknown" {
					wantApplies = 2
					if !errors.Is(context.Cause(jobCtx), document.ErrUnknownCommit) {
						t.Fatalf("unknown commit not surfaced: %v", context.Cause(jobCtx))
					}
				}
				if f.applied-applyStart != wantApplies || f.acks != 0 {
					t.Fatalf("projection applies = %d, ACKs = %d; stale remainder must not run", f.applied-applyStart, f.acks)
				}
			})
		})
	}
}
