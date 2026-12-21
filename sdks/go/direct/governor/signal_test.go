package governor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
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
		check := func(signal string, limit int) {
			t.Helper()
			synctest.Wait()
			if got := g.Snapshot(); got.Signal != signal || got.Limit != limit {
				t.Fatalf("expected %q with %d slots, got %+v", signal, limit, got)
			}
		}
		check("invalid", 1)
		// A missing signal still admits work with spacing.
		start := time.Now()
		acquire(t, g)
		g.Release(false)
		acquire(t, g)
		if elapsed := time.Since(start); elapsed != 10*time.Millisecond {
			t.Fatalf("missing feedback allowed incorrect spacing %v", elapsed)
		}
		publish(time.Now().UnixMilli(), 15000)
		// Poll recovers and wakes a queued waiter even while the previous RPC runs.
		acquire(t, g)
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Fatalf("unexpected poll interval %v", elapsed)
		}
		check("healthy", 4)
		publish(time.Now().UnixMilli(), 15001)
		time.Sleep(time.Second)
		check("high", 1)
		g.Release(false)
		g.Release(false)
		publish(time.Now().UnixMilli(), 1)
		time.Sleep(time.Second)
		check("healthy", 4)
		if err := os.Remove(c.ApplyLatencyFile); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		check("invalid", 1)
		publish(time.Now().UnixMilli(), 1)
		time.Sleep(time.Second)
		check("healthy", 4)
		// No further reads can refresh a sample after the monitor stops.
		stop()
		time.Sleep(29 * time.Second)
		check("healthy", 4)
		time.Sleep(time.Millisecond)
		check("stale", 1)
	})
}
