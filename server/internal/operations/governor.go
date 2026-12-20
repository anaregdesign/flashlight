package operations

import (
	"github.com/anaregdesign/flashlight/server/internal/governor"
	"github.com/prometheus/client_golang/prometheus"
)

// Read all effective limits from the same admission decision instant.
type limits struct {
	gate                                                        *governor.Gate
	active, waiting, limit, reserved, spacing, cooldown, signal *prometheus.Desc
}

func (m *Metrics) ObserveGate(g *governor.Gate) {
	if m == nil {
		return
	}
	desc := func(name, help string) *prometheus.Desc { return prometheus.NewDesc(prefix+name, help, nil, nil) }
	m.registry.MustRegister(&limits{gate: g,
		active:   desc("in_flight", "Admitted reconciliation attempts."),
		waiting:  desc("waiting", "Queued reconciliation attempts."),
		limit:    desc("concurrency_limit", "Effective limit for new attempts."),
		reserved: desc("reserved_bytes", "Encoded planning reservation for running attempts."),
		spacing:  desc("min_interval_seconds", "Effective minimum start spacing."),
		cooldown: desc("contended", "Whether the conflict cooldown is active."),
		signal:   prometheus.NewDesc(prefix+"feedback", "Current foreground latency signal.", []string{"state"}, nil),
	})
}

func (l *limits) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{l.active, l.waiting, l.limit, l.reserved, l.spacing, l.cooldown, l.signal} {
		ch <- d
	}
}
func (l *limits) Collect(ch chan<- prometheus.Metric) {
	s := l.gate.Snapshot()
	value := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, labels...)
	}
	value(l.active, float64(s.Running))
	value(l.waiting, float64(s.Waiting))
	value(l.limit, float64(s.Limit))
	value(l.reserved, float64(s.ReservedMiB<<20))
	value(l.spacing, s.Interval.Seconds())
	value(l.cooldown, flag(s.Contended))
	value(l.signal, 1, s.Signal)
}
