package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
)

func TestApplyFeedback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "latency")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := New()
		if err := m.ConfigureApplyLatency(""); err != nil || m.applyLatency != nil {
			t.Fatal("disabled publisher created state")
		}
		if err := m.ConfigureApplyLatency(path); err != nil {
			t.Fatal(err)
		}
		var wakes int
		task, ok := m.ApplyLatencyTask(func() { wakes++ })
		if !ok {
			t.Fatal("publisher task was not created")
		}
		if task.Cost != (workerpool.Cost{Controls: 1, Bytes: 1 << 20}) {
			t.Fatalf("Apply publisher cost %+v", task.Cost)
		}
		c := governor.DefaultConfig()
		c.ApplyLatencyFile, c.ApplyBudget = path, 18*time.Microsecond
		g, err := governor.New(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		refresh, ok := g.RefreshTask(nil)
		if !ok {
			t.Fatal("governor refresh task was not enabled")
		}
		synctest.Wait()
		if result := task.Step(ctx); result.More {
			t.Fatalf("idle publisher scheduled periodic work: %+v", result)
		}
		step := func(after time.Duration) {
			t.Helper()
			time.Sleep(after)
			synctest.Wait()
		}
		assertFile := func(want latencySample) {
			t.Helper()
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want.encode()) {
				t.Fatalf("wanted %+v, got %s (%v)", want, got, err)
			}
		}
		for i := 1; i <= 18; i++ {
			done := m.observeCall("Apply")
			time.Sleep(time.Duration(i) * time.Microsecond)
			done(nil)
		}
		done := m.observeCall("Apply")
		time.Sleep(18*time.Microsecond + 1)
		done(errors.New("failed request still contributes"))
		done = m.observeCall("Apply")
		time.Sleep(time.Second)
		done(nil)
		if wakes != 1 {
			t.Fatalf("first sample wake count %d", wakes)
		}
		if result := task.Step(ctx); result.More || result.Next.IsZero() {
			t.Fatalf("publisher did not defer until its window ends: %+v", result)
		}
		step(samplePeriod)
		if result := task.Step(ctx); result.More {
			t.Fatalf("publisher scheduled idle work: %+v", result)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var first latencySample
		if err := json.Unmarshal(got, &first); err != nil || first.P95US != 19 {
			t.Fatalf("unexpected first sample %s (%v)", got, err)
		}
		if got := m.ServingApplyLatencySample(); got.UnixMS != first.UnixMS || got.P95US != uint64(first.P95US) {
			t.Fatalf("serving sample link returned %+v, published %+v", got, first)
		}
		step(time.Second)
		assertFile(first)
		refreshAdmission := func() {
			t.Helper()
			a := g.NewAdmission()
			ready, _, err := a.TryAcquire(ctx)
			if err != nil || ready {
				t.Fatalf("stale sample was not deferred: ready=%v err=%v", ready, err)
			}
			if result := refresh.Step(ctx); result.Err != nil {
				t.Fatal(result.Err)
			}
			ready, _, err = a.TryAcquire(ctx)
			if err != nil || !ready {
				t.Fatalf("refreshed sample did not admit: ready=%v err=%v", ready, err)
			}
			a.Release(false)
			a.Cancel()
		}
		refreshAdmission()
		if got := g.Snapshot(); got.Signal != "high" || got.Limit != 1 {
			t.Fatalf("slow signal did not reduce admission: %+v", got)
		}
		m.observeCall("Apply")(nil)
		step(samplePeriod)
		if result := task.Step(ctx); result.More {
			t.Fatalf("publisher scheduled idle work: %+v", result)
		}
		last := readLatencySample(t, path)
		step(time.Second)
		assertFile(last)
		refreshAdmission()
		if got := g.Snapshot(); got.Signal != "healthy" || got.Limit != 4 {
			t.Fatalf("recovered signal did not restore admission: %+v", got)
		}
		cancel()
		assertFile(last)
	})
}

func readLatencySample(t *testing.T, path string) latencySample {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var sample latencySample
	if err := json.Unmarshal(data, &sample); err != nil {
		t.Fatal(err)
	}
	return sample
}

func TestApplySampleBound(t *testing.T) {
	var w applyWindow
	var wg sync.WaitGroup
	for range 128 {
		wg.Go(func() { w.record(time.Minute) })
	}
	wg.Wait()
	for range 1024 {
		w.record(5 * time.Microsecond)
	}
	w.mu.Lock()
	w.started = time.Now().Add(-samplePeriod)
	w.mu.Unlock()
	if s, ok := w.capture(); !ok || s.P95US != 5 {
		t.Fatalf("included overwritten observations %+v", s)
	}
	if _, ok := w.capture(); ok {
		t.Fatal("refreshed empty window")
	}
}

func TestApplyOutputOwnership(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "latency")
	want := latencySample{42, 100}
	if err := want.write(path); err != nil {
		t.Fatal(err)
	}
	if err := checkOutput(path); err != nil {
		t.Fatalf("could not reuse existing output: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("preserve me"), 0600); err != nil {
		t.Fatal(err)
	}
	m := New()
	for _, invalid := range []string{link, other, dir, "relative"} {
		if err := m.ConfigureApplyLatency(invalid); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
	for _, invalid := range []string{link, other, dir} {
		if err := want.write(invalid); err == nil {
			t.Fatalf("overwrote %s", invalid)
		}
	}
	if got, err := os.ReadFile(other); err != nil || string(got) != "preserve me" {
		t.Fatal("changed unrelated contents")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := checkOutput(path); err == nil {
		t.Fatal("accepted nonprivate sample")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Fatalf("abandoned temporary file: %v %v", entries, err)
	}
}
