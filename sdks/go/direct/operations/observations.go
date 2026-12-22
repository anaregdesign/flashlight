package operations

import (
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"strconv"
	"sync"
	"time"

	hitch "github.com/anaregdesign/hitch/sdk"
	"github.com/prometheus/client_golang/prometheus"
)

// Keep only scalar measurements. Neither a worker identity nor an SDK response
// is retained. A scrape sees one immutable observation per partition.
type observation struct {
	at, lag, pending, age, retained, capacity, assigned float64
}

type observations struct {
	samples                                             sync.Map // uint32 to *observation
	at, lag, pending, age, retained, capacity, assigned *prometheus.Desc
}

func newObservations() *observations {
	desc := func(name, help string) *prometheus.Desc {
		return prometheus.NewDesc(prefix+name, help, []string{"partition"}, nil)
	}
	return &observations{
		at:       desc("inspect_timestamp_seconds", "Last valid reserved Group observation, in Unix seconds."),
		lag:      desc("lag_events", "Topic end minus durable progress at the last observation."),
		pending:  desc("pending_bytes", "Pending event bytes for this Group at the last observation."),
		age:      desc("oldest_pending_seconds", "Oldest pending age at the last observation."),
		retained: desc("retained_bytes", "Retained Topic bytes at the last observation."),
		capacity: desc("capacity_bytes", "Topic retention capacity in bytes at the last observation."),
		assigned: desc("assigned", "Whether a managed consumer was assigned at observation time."),
	}
}

func (m *Metrics) InspectAt(i uint32, s *hitch.ClusterInspectResponse, observed time.Time) {
	if m == nil {
		return
	}
	if !s.GetExists() || i >= s.Partitions || s.Partitions > document.MaxProjectionPartitions || s.OffsetExpired ||
		s.NextOffset > s.EndOffset || s.NextOffset < s.OldestOffset || observed.IsZero() {
		m.invalid.Inc()
		return
	}
	m.observations.samples.Store(i, &observation{
		at:       float64(observed.UnixMilli()) / 1000,
		lag:      float64(s.EndOffset - s.NextOffset),
		age:      float64(s.OldestAgeMillis) / 1000,
		pending:  float64(s.PendingBytes),
		retained: float64(s.RetainedBytes),
		capacity: float64(s.CapacityBytes),
		assigned: flag(s.Assignment.GetConsumer() != ""),
	})
}

func (o *observations) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{o.at, o.lag, o.pending, o.age, o.retained, o.capacity, o.assigned} {
		ch <- d
	}
}

func (o *observations) Collect(ch chan<- prometheus.Metric) {
	o.samples.Range(func(key, value any) bool {
		s := value.(*observation)
		id := strconv.Itoa(int(key.(uint32)))
		gauge := func(d *prometheus.Desc, v float64) {
			ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, id)
		}
		gauge(o.at, s.at)
		gauge(o.lag, s.lag)
		gauge(o.age, s.age)
		gauge(o.pending, s.pending)
		gauge(o.retained, s.retained)
		gauge(o.capacity, s.capacity)
		gauge(o.assigned, s.assigned)
		return true
	})
}
