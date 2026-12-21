//go:build leandiff

package governor

import (
	"encoding/json"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestLeanGovernor(t *testing.T) {
	var cases struct {
		Configs []struct {
			Concurrency, BatchKeys, WorkMiB int
			Interval                        time.Duration
			Valid                           bool
		}
		Policies []struct {
			Now, Interval time.Duration
			Wall          int64
			Latency       uint64
			Limit         int
		}
	}
	data, err := os.ReadFile(os.Getenv("FLASHLIGHT_LEAN_CASES"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Configs) != 10 || len(cases.Policies) != 48 {
		t.Fatalf("config/policy cases: %d/%d", len(cases.Configs), len(cases.Policies))
	}
	for _, c := range cases.Configs {
		cfg := Config{Concurrency: c.Concurrency, BatchKeys: c.BatchKeys, WorkMiB: c.WorkMiB, MinInterval: c.Interval}
		if err := cfg.Validate(); (err == nil) != c.Valid {
			t.Errorf("%+v: %v", c, err)
		}
	}
	for _, c := range cases.Policies {
		synctest.Test(t, func(t *testing.T) {
			g := gateForTest(t, DefaultConfig())
			acquire(t, g)
			time.Sleep(time.Nanosecond)
			g.Release(true)
			time.Sleep(c.Now - time.Nanosecond)
			// Map the model's wall clock and stamp into the virtual clock
			// without changing their difference or the monotonic deadline.
			g.config.ApplyBudget = time.Microsecond
			g.sample = sample{unixMS: time.Now().UnixMilli() - c.Wall + 100, p95US: c.Latency}
			s := g.Snapshot()
			if s.Limit != c.Limit || s.Interval != c.Interval {
				t.Errorf("%+v: got %+v", c, s)
			}
		})
	}
	t.Logf("checked %d configurations and %d post-conflict snapshots", len(cases.Configs), len(cases.Policies))
}
