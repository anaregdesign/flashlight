package metrics

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/governor"
)

func TestApplyFeedback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "latency")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := New()
		if err := m.PublishApplyLatency(ctx, ""); err != nil || m.applyLatency != nil {
			t.Fatal("disabled publisher created state")
		}
		if err := m.PublishApplyLatency(ctx, path); err != nil {
			t.Fatal(err)
		}
		c := governor.DefaultConfig()
		c.ApplyLatencyFile, c.ApplyBudget = path, 18*time.Microsecond
		g, err := governor.New(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		start := time.Now()
		step := func(after time.Duration) {
			t.Helper()
			time.Sleep(time.Until(start.Add(after)))
			synctest.Wait()
		}
		assertFile := func(want latencySample) {
			t.Helper()
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want.encode()) {
				t.Fatalf("wanted %+v, got %s (%v)", want, got, err)
			}
		}
		m.observeCall("Get")(nil)
		step(samplePeriod)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("published without any Apply calls")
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
		step(2 * samplePeriod)
		first := latencySample{start.Add(2 * samplePeriod).UnixMilli(), 19}
		assertFile(first)
		step(3 * samplePeriod)
		assertFile(first)
		if got := g.Snapshot(); got.Signal != "high" || got.Limit != 1 {
			t.Fatalf("slow signal did not reduce admission: %+v", got)
		}
		m.observeCall("Apply")(nil)
		step(4*samplePeriod + time.Second)
		last := latencySample{start.Add(4 * samplePeriod).UnixMilli(), 1}
		assertFile(last)
		if got := g.Snapshot(); got.Signal != "healthy" || got.Limit != 4 {
			t.Fatalf("recovered signal did not restore admission: %+v", got)
		}
		m.observeCall("Apply")(nil)
		cancel()
		step(6 * samplePeriod)
		assertFile(last)
	})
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
		if err := m.PublishApplyLatency(t.Context(), invalid); err == nil {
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
