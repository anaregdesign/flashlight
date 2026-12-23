package governor

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/camp/workerpool"
)

func TestLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample")
	for _, c := range []Config{
		DefaultConfig(),
		{Concurrency: 1, BatchKeys: 1, WorkMiB: 5, MinInterval: time.Second},
		{Concurrency: 4, BatchKeys: 16, WorkMiB: 20, ApplyLatencyFile: path, ApplyBudget: time.Microsecond},
		{Concurrency: 4, BatchKeys: 16, WorkMiB: 80, ApplyLatencyFile: path, ApplyBudget: time.Minute},
	} {
		if err := c.Validate(); err != nil {
			t.Errorf("rejected %+v: %v", c, err)
		}
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Concurrency = 0 },
		func(c *Config) { c.Concurrency = 5 },
		func(c *Config) { c.BatchKeys = 0 },
		func(c *Config) { c.BatchKeys = 17 },
		func(c *Config) { c.WorkMiB = 19 },
		func(c *Config) { c.WorkMiB = 81 },
		func(c *Config) { c.MinInterval = -1 },
		func(c *Config) { c.MinInterval = time.Second + 1 },
		func(c *Config) { c.ApplyLatencyFile = path },
		func(c *Config) { c.ApplyBudget = 1 },
		func(c *Config) { c.ApplyBudget = time.Second },
		func(c *Config) { c.ApplyLatencyFile, c.ApplyBudget = "relative", time.Second },
		func(c *Config) { c.ApplyLatencyFile, c.ApplyBudget = path, -time.Second },
		func(c *Config) { c.ApplyLatencyFile, c.ApplyBudget = path, time.Microsecond+1 },
		func(c *Config) { c.ApplyLatencyFile, c.ApplyBudget = path, time.Minute+time.Microsecond },
	} {
		c := DefaultConfig()
		change(&c)
		if _, err := New(t.Context(), c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func gateForTest(t *testing.T, cfg Config) *Gate {
	t.Helper()
	g, err := New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func acquire(t *testing.T, g *Gate) {
	t.Helper()
	if err := g.Acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestSharedReservations(t *testing.T) {
	c := DefaultConfig()
	c.BatchKeys, c.WorkMiB = 8, 40
	g := gateForTest(t, c)
	if g.BatchKeys() != 8 || g.Snapshot().Limit != 3 {
		t.Fatal("did not round down the number of whole reservations")
	}
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			for range 16 {
				if err := g.Acquire(t.Context()); err != nil {
					t.Error(err)
					return
				}
				s := g.Snapshot()
				if s.Running < 1 || s.Running > 3 || s.ReservedMiB != 12*s.Running || s.ReservedMiB > 40 {
					t.Errorf("invalid reservation %+v", s)
				}
				g.Release(false)
			}
		})
	}
	wg.Wait()
	if s := g.Snapshot(); s.Running != 0 || s.Waiting != 0 || s.ReservedMiB != 0 {
		t.Fatalf("leaked permits %+v", s)
	}
}

func TestQueueCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := DefaultConfig()
		c.Concurrency = 1
		g := gateForTest(t, c)
		acquire(t, g)
		var cancel [4]context.CancelFunc
		done := make(chan int, len(cancel))
		for i := range cancel {
			ctx, stop := context.WithCancel(t.Context())
			cancel[i] = stop
			defer stop()
			go func() {
				err := g.Acquire(ctx)
				if (i == 0 || i == 2) != errors.Is(err, context.Canceled) {
					t.Errorf("waiter %d: %v", i, err)
				}
				done <- i
			}()
			synctest.Wait()
		}
		// Neither the queue head nor a later cancelled waiter can spend a slot.
		for _, i := range []int{2, 0} {
			cancel[i]()
			if got := <-done; got != i {
				t.Fatalf("unexpected cancellation %d", got)
			}
		}
		if s := g.Snapshot(); s.Running != 1 || s.Waiting != 2 {
			t.Fatalf("unexpected queue after cancellation %+v", s)
		}
		for _, i := range []int{1, 3} {
			g.Release(false)
			if got := <-done; got != i {
				t.Fatalf("out-of-order start %d", got)
			}
		}
		g.Release(false)
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if !errors.Is(g.Acquire(ctx), context.Canceled) || g.Snapshot().Running != 0 {
			t.Fatal("already cancelled attempt acquired a permit")
		}
	})
}

func TestSpacingOnRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := DefaultConfig()
		c.MinInterval = 20 * time.Millisecond
		g := gateForTest(t, c)
		start := time.Now()
		acquire(t, g)
		g.Release(true)
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Millisecond)
		defer stop()
		if !errors.Is(g.Acquire(ctx), context.DeadlineExceeded) {
			t.Fatal("ignored cancellation while pacing")
		}
		acquire(t, g)
		if elapsed := time.Since(start); elapsed != c.MinInterval {
			t.Fatalf("retry started after %v", elapsed)
		}
		g.Release(true)
		time.Sleep(time.Second - time.Millisecond)
		if s := g.Snapshot(); !s.Contended || s.Limit != 1 || s.Interval != c.MinInterval {
			t.Fatalf("second conflict did not renew cooldown %+v", s)
		}
		time.Sleep(time.Millisecond)
		if g.Snapshot().Contended {
			t.Fatal("expired cooldown")
		}
		// A long idle interval cannot be banked to cover concurrent starts.
		start = time.Now()
		acquire(t, g)
		acquire(t, g)
		if elapsed := time.Since(start); elapsed != c.MinInterval {
			t.Fatalf("start spacing after idle %v", elapsed)
		}
		g.Release(false)
		g.Release(false)
	})
}

func TestConflictDrainsWithoutRevoking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := gateForTest(t, DefaultConfig())
		for range 4 {
			acquire(t, g)
		}
		g.Release(true)
		if s := g.Snapshot(); s.Running != 3 || s.Limit != 1 || s.Interval != 10*time.Millisecond {
			t.Fatalf("incorrect reduction %+v", s)
		}
		// A waiter becomes eligible at expiry without a concurrent Release.
		start := time.Now()
		acquire(t, g)
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Fatalf("unexpected admission while draining after %v", elapsed)
		}
		for range 4 {
			g.Release(false)
		}
	})
}

func TestConflictRetryBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := gateForTest(t, DefaultConfig())
		at := time.Now()
		acquire(t, g)
		time.Sleep(time.Nanosecond)
		g.Release(true)
		time.Sleep(time.Nanosecond)
		done := make(chan struct{})
		go func() { defer close(done); acquire(t, g); g.Release(false) }()
		synctest.Wait()
		s := g.Snapshot()
		t.Logf("at %v, running=%d, queued=%d, limit=%d, interval=%v", time.Since(at), s.Running, s.Waiting, s.Limit, s.Interval)
		if s.Running != 0 || s.Waiting != 1 || s.Limit != 1 || s.Interval != 10*time.Millisecond {
			t.Fatal(s)
		}
		<-done
		t.Logf("retry starts at %v", time.Since(at))
		if time.Since(at) != 10*time.Millisecond {
			t.Fatal("unexpected timing")
		}
	})
}

func TestPendingAdmissionYieldsWorkerAndControl(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.MinInterval = time.Second
		g := gateForTest(t, cfg)
		limits := workerpool.DefaultLimits()
		limits.Workers, limits.Controls = 1, 1
		pool, err := workerpool.New(limits)
		if err != nil {
			t.Fatal(err)
		}
		admission := g.NewAdmission()
		pending := make(chan struct{})
		peerRan := make(chan struct{})
		first := true
		if err := pool.Register(workerpool.Task{ID: "projection", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			if first {
				first = false
				ready, _, err := admission.TryAcquire(ctx)
				if err != nil || !ready {
					return workerpool.Result{Err: errors.New("initial admission failed")}
				}
				result := workerpool.WithWorker(ctx, func(context.Context) workerpool.Result {
					admission.Release(false)
					return workerpool.Result{}
				})
				if result.Err != nil {
					return result
				}
				return workerpool.Result{More: true}
			}
			ready, next, err := admission.TryAcquire(ctx)
			if err != nil || ready {
				return workerpool.Result{Err: errors.New("expected paced admission")}
			}
			close(pending)
			_ = pool.Wake("peer")
			return workerpool.Result{Next: next}
		}}); err != nil {
			t.Fatal(err)
		}
		if err := pool.Register(workerpool.Task{ID: "peer", Cost: workerpool.Cost{Controls: 1}, Step: func(ctx context.Context) workerpool.Result {
			select {
			case <-pending:
			default:
				return workerpool.Result{Next: time.Now().Add(time.Hour)}
			}
			result := workerpool.WithWorker(ctx, func(context.Context) workerpool.Result {
				close(peerRan)
				return workerpool.Result{}
			})
			return result
		}}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		start := time.Now()
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		select {
		case <-peerRan:
			if elapsed := time.Since(start); elapsed >= time.Second {
				t.Fatalf("peer ran after interval: %v", elapsed)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("peer could not use the single Worker and Control while admission was paced")
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		admission.Cancel()
	})
}
