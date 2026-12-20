package operations

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/governor"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func scrape(t *testing.T, m *Metrics, expected ...string) string {
	t.Helper()
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	data := w.Body.String()
	for _, line := range expected {
		if !strings.Contains(data, "\n"+prefix+line+"\n") {
			t.Errorf("missing %q", line)
		}
	}
	return data
}

func TestIndependentPartitionObservation(t *testing.T) {
	m := New()
	s := &hitch.ClusterInspectResponse{Exists: true, Partitions: 256, NextOffset: 2, EndOffset: 4,
		OldestAgeMillis: 3500, PendingBytes: 7, RetainedBytes: 10, CapacityBytes: 32,
		Assignment: &hitch.ClusterAssignment{Consumer: "private-id"}}
	m.InspectAt(255, s, time.UnixMilli(12345))
	m.Ack(255, 12)
	m.Owned(255, true)
	s.NextOffset = 8
	m.InspectAt(255, s, time.Now())
	m.InspectAt(255, nil, time.Now())
	m.InspectAt(256, s, time.Now())
	m.Owned(256, true)
	m.Ack(256, 1)
	m.Scan(time.Now(), errors.New("private-id"))
	m.Rebalance(nil)
	data := scrape(t, m,
		`inspect_timestamp_seconds{partition="255"} 12.345`,
		`lag_events{partition="255"} 2`, `pending_bytes{partition="255"} 7`,
		`oldest_pending_seconds{partition="255"} 3.5`, `retained_bytes{partition="255"} 10`,
		`capacity_bytes{partition="255"} 32`, `assigned{partition="255"} 1`,
		`running{partition="255"} 1`, `acked_events_total{partition="255"} 12`,
		`invalid_observations_total 3`, `scans_total{result="error"} 1`,
		`scan_success_timestamp_seconds 0`, `rebalances_total{result="success"} 1`)
	if strings.Contains(data, "private-id") || strings.Contains(data, `partition="256"`) {
		t.Fatal("unbounded label")
	}
}

func TestGateAndProgress(t *testing.T) {
	m := New()
	g, err := governor.New(t.Context(), governor.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	m.ObserveGate(g)
	if err := g.Acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.Attempt()
	scrape(t, m, "in_flight 1", "concurrency_limit 4", "reserved_bytes 2.097152e+07", `feedback{state="disabled"} 1`)
	g.Release(true)
	m.Retry()
	m.Conflict()
	m.Unknown()
	m.Rebuild(2, 11, true)
	scrape(t, m, "in_flight 0", "concurrency_limit 1", "contended 1", "min_interval_seconds 0.01",
		"attempts_total 1", "conflicts_total 1", "retries_total 1", "unknown_commits_total 1",
		"rebuild_pages 2", "rebuild_records 11", "rebuild_complete 1")
}
