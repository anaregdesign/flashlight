// Package operations observes one background process. No scrape issues an RPC.
package operations

import (
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const prefix = "flashlight_projection_"

// Only the reserved Group is observed. A nil receiver disables observations.
type Metrics struct {
	registry                                       *prometheus.Registry
	observations                                   *observations
	owned, ackTime                                 *prometheus.GaugeVec
	events                                         *prometheus.CounterVec
	lastScan, pages, records, done                 prometheus.Gauge
	scans, plans                                   *prometheus.CounterVec
	attempts, conflicts, retries, unknown, invalid prometheus.Counter
	duration                                       prometheus.Histogram
}

func New() *Metrics {
	r := prometheus.NewRegistry()
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	f := promauto.With(r)
	partition := func(name, help string) *prometheus.GaugeVec {
		return f.NewGaugeVec(prometheus.GaugeOpts{Name: prefix + name, Help: help}, []string{"partition"})
	}
	gauge := func(name, help string) prometheus.Gauge {
		return f.NewGauge(prometheus.GaugeOpts{Name: prefix + name, Help: help})
	}
	counter := func(name, help string) prometheus.Counter {
		return f.NewCounter(prometheus.CounterOpts{Name: prefix + name, Help: help})
	}
	outcomes := func(name, help string) *prometheus.CounterVec {
		return f.NewCounterVec(prometheus.CounterOpts{Name: prefix + name, Help: help}, []string{"result"})
	}
	samples := newObservations()
	r.MustRegister(samples)
	return &Metrics{
		registry:     r,
		observations: samples,
		owned:        partition("running", "Whether this process has a task for the partition, including drain."),
		ackTime:      partition("ack_timestamp_seconds", "Most recent confirmed local ACK reply in Unix seconds."),
		events:       f.NewCounterVec(prometheus.CounterOpts{Name: prefix + "acked_events_total", Help: "Events covered by locally confirmed ACK vectors."}, []string{"partition"}),
		lastScan:     gauge("scan_success_timestamp_seconds", "Most recent successful full control pass, in Unix seconds."),
		scans:        outcomes("scans_total", "Completed full control passes."),
		plans:        outcomes("rebalances_total", "Rebalance submissions, including partial failures."),
		duration:     f.NewHistogram(prometheus.HistogramOpts{Name: prefix + "scan_duration_seconds", Help: "Time to finish a full control pass.", Buckets: prometheus.ExponentialBuckets(0.01, 2, 17)}),
		attempts:     counter("attempts_total", "Admitted reconciliation attempts, including checks and subdivisions."),
		conflicts:    counter("conflicts_total", "Read-view, transaction or guard conflicts."),
		retries:      counter("retries_total", "Retries after a failed attempt, stream or control pass."),
		unknown:      counter("unknown_commits_total", "Reconciliation attempts with an uncertain decision."),
		invalid:      counter("invalid_observations_total", "Inconsistent reserved Group samples discarded."),
		pages:        gauge("rebuild_pages", "Confirmed nonempty scan pages, including resumed progress."),
		records:      gauge("rebuild_records", "Confirmed records, including markers and resumed progress."),
		done:         gauge("rebuild_complete", "Whether this rebuild has completed."),
	}
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{MaxRequestsInFlight: 2})
}

func (m *Metrics) Owned(i uint32, active bool) {
	if m != nil && i < document.MaxProjectionPartitions {
		m.owned.WithLabelValues(strconv.Itoa(int(i))).Set(flag(active))
	}
}

func (m *Metrics) Ack(i uint32, events int) {
	if m != nil && i < document.MaxProjectionPartitions && events > 0 {
		id := strconv.Itoa(int(i))
		m.events.WithLabelValues(id).Add(float64(events))
		m.ackTime.WithLabelValues(id).SetToCurrentTime()
	}
}

func flag(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func outcome(err error) string {
	if err != nil {
		return "error"
	}
	return "success"
}

func (m *Metrics) Scan(start time.Time, err error) {
	if m == nil {
		return
	}
	m.scans.WithLabelValues(outcome(err)).Inc()
	m.duration.Observe(time.Since(start).Seconds())
	if err == nil {
		m.lastScan.SetToCurrentTime()
	}
}

func (m *Metrics) Rebalance(err error) {
	if m != nil {
		m.plans.WithLabelValues(outcome(err)).Inc()
	}
}

func (m *Metrics) Attempt() {
	if m != nil {
		m.attempts.Inc()
	}
}

func (m *Metrics) Conflict() {
	if m != nil {
		m.conflicts.Inc()
	}
}

func (m *Metrics) Retry() {
	if m != nil {
		m.retries.Inc()
	}
}

func (m *Metrics) Unknown() {
	if m != nil {
		m.unknown.Inc()
	}
}

func (m *Metrics) Rebuild(pages, records uint64, done bool) {
	if m != nil {
		m.pages.Set(float64(pages))
		m.records.Set(float64(records))
		m.done.Set(flag(done))
	}
}
