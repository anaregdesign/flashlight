package governor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/camp/workerpool"
)

func TestSampleFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "latency")
	if readSample(dir) != (sample{}) || readSample(path) != (sample{}) {
		t.Fatal("accepted a directory or a missing sample")
	}
	const valid = `{"p95_us":1, "unix_ms":42}`
	write := func(data string) sample {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return readSample(path)
	}
	if got := write(valid + strings.Repeat(" ", 256-len(valid))); got != (sample{42, 1}) {
		t.Fatalf("unexpected sample %+v", got)
	}
	for _, invalid := range []string{
		valid + strings.Repeat(" ", 257-len(valid)),
		valid + "{}", "", "[]", "{}", valid[:len(valid)-1],
		`{"unix_ms":1,"p95_us":0}`,
		`{"unix_ms":1,"p95_us":null}`,
		`{"unix_ms":1,"p95_us":1e2}`,
		`{"unix_ms":1,"p95_us":1.5}`,
		`{"unix_ms":1,"p95_us":18446744073709551616}`,
		`{"unix_ms":1,"P95_US":1}`,
		`{"unix_ms":1,"unix_ms":2}`,
		`{"p95_us":1,"p95_us":1}`,
		`{"unix_ms":1,"p95_us":2,"p95_us":1}`,
		`{"unix_ms":1,"p95_us":2,"other":1}`,
		`{"unix_ms":1}`,
		`{"unix_ms":0,"p95_us":2}`,
		`{"unix_ms":-1,"p95_us":2}`,
		`{"unix_ms":"1","p95_us":2}`,
		`{"unix_ms":9223372036854775807,"p95_us":2}`,
	} {
		if got := write(invalid); got != (sample{}) {
			t.Errorf("accepted invalid input %q", invalid)
		}
	}
}

func TestRefreshIsDemandDrivenCoalescedAndRechecked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var high atomic.Bool
		source := func() Sample {
			calls.Add(1)
			p95 := uint64(1)
			if high.Load() {
				p95 = 100
			}
			return Sample{UnixMS: time.Now().UnixMilli(), P95US: p95}
		}
		cfg := DefaultConfig()
		cfg.ApplyLatencySource, cfg.ApplyBudget = source, 10*time.Microsecond
		g, err := New(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		pool, err := workerpool.New(workerpool.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		task, ok := g.RefreshTask(func() { _ = pool.Wake(RefreshTaskID) })
		if !ok {
			t.Fatal("feedback refresh task was not enabled")
		}
		if task.Cost != (workerpool.Cost{Controls: 1, Bytes: 1 << 20}) {
			t.Fatalf("governor refresh cost %+v", task.Cost)
		}
		if err := pool.Register(task); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- pool.Run(ctx) }()
		<-pool.Started()
		defer func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		}()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("idle refreshes=%d, want initial read only", got)
		}

		high.Store(true)
		first, second := g.NewAdmission(), g.NewAdmission()
		if ready, next, err := first.TryAcquire(t.Context()); err != nil || ready || !next.IsZero() {
			t.Fatalf("stale demand: ready=%v next=%v err=%v", ready, next, err)
		}
		if ready, _, err := second.TryAcquire(t.Context()); err != nil || ready {
			t.Fatalf("second demand: ready=%v err=%v", ready, err)
		}
		synctest.Wait()
		if got := calls.Load(); got != 2 || g.Snapshot().Signal != "high" {
			t.Fatalf("demand refreshes=%d snapshot=%+v", got, g.Snapshot())
		}
		if ready, _, err := first.TryAcquire(t.Context()); err != nil || !ready {
			t.Fatalf("admission did not recheck fresh high sample: ready=%v err=%v", ready, err)
		}
		if got := g.Snapshot(); got.Limit != 1 || got.Signal != "high" {
			t.Fatalf("high sample did not reduce admission: %+v", got)
		}
		first.Release(false)
		first.Cancel()
		second.Cancel()

		time.Sleep(500 * time.Millisecond)
		third := g.NewAdmission()
		if ready, _, err := third.TryAcquire(t.Context()); err != nil || !ready {
			t.Fatalf("sub-second demand: ready=%v err=%v", ready, err)
		}
		third.Release(false)
		if got := calls.Load(); got != 2 {
			t.Fatalf("refreshed more than once per second: %d", got)
		}
		time.Sleep(500 * time.Millisecond)
		fourth := g.NewAdmission()
		if ready, next, err := fourth.TryAcquire(t.Context()); err != nil || ready || !next.IsZero() {
			t.Fatalf("one-second demand: ready=%v next=%v err=%v", ready, next, err)
		}
		synctest.Wait()
		if got := calls.Load(); got != 3 {
			t.Fatalf("one-second demand refreshes=%d", got)
		}
		fourth.Cancel()
	})
}

func TestSignalOnAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		c := DefaultConfig()
		c.ApplyLatencyFile, c.ApplyBudget = filepath.Join(dir, "signal"), 15*time.Millisecond
		publish := func(stamp int64, p95 int) {
			t.Helper()
			tmp := filepath.Join(dir, "temporary")
			data := fmt.Sprintf("{\"unix_ms\":%d,\"p95_us\":%d}\n", stamp, p95)
			if err := os.WriteFile(tmp, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(tmp, c.ApplyLatencyFile); err != nil {
				t.Fatal(err)
			}
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		g, err := New(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		pool, err := workerpool.New(workerpool.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		task, ok := g.RefreshTask(func() { _ = pool.Wake("flashlight/governor/sample") })
		if !ok {
			t.Fatal("feedback refresh task was not enabled")
		}
		if err := pool.Register(task); err != nil {
			t.Fatal(err)
		}
		poolCtx, stopPool := context.WithCancel(t.Context())
		poolDone := make(chan error, 1)
		go func() { poolDone <- pool.Run(poolCtx) }()
		<-pool.Started()
		defer func() {
			stopPool()
			if err := <-poolDone; err != nil {
				t.Error(err)
			}
		}()
		check := func(signal string, limit int) {
			t.Helper()
			if got := g.Snapshot(); got.Signal != signal || got.Limit != limit {
				t.Fatalf("expected %q with %d slots, got %+v", signal, limit, got)
			}
		}
		check("invalid", 1)
		acquire(t, g)
		g.Release(false)
		time.Sleep(time.Second)
		synctest.Wait()
		publish(time.Now().UnixMilli(), 15000)
		acquire(t, g)
		g.Release(false)
		check("healthy", 4)

		publish(time.Now().UnixMilli(), 15001)
		time.Sleep(time.Second)
		synctest.Wait()
		check("healthy", 4)
		acquire(t, g)
		g.Release(false)
		check("high", 1)

		publish(time.Now().UnixMilli(), 1)
		time.Sleep(time.Second)
		synctest.Wait()
		acquire(t, g)
		g.Release(false)
		check("healthy", 4)

		if err := os.Remove(c.ApplyLatencyFile); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		acquire(t, g)
		g.Release(false)
		check("invalid", 1)

		publish(time.Now().Add(-31*time.Second).UnixMilli(), 1)
		time.Sleep(time.Second)
		synctest.Wait()
		acquire(t, g)
		g.Release(false)
		check("stale", 1)
	})
}
