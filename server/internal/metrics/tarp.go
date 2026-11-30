package metrics

import (
	"time"

	"github.com/anaregdesign/tarp"
	"github.com/prometheus/client_golang/prometheus"
)

type tarpStatsSource interface {
	Stats() tarp.Stats
	CommitStats() tarp.CommitStats
	AutoCompactionStatus() tarp.AutoCompactionStatus
	Fenced() bool
}

type tarpSnapshot struct {
	tarp.Stats
	tarp.AutoCompactionStatus
	fenced bool
}

type tarpMetric struct {
	desc      *prometheus.Desc
	valueType prometheus.ValueType
	value     func(tarpSnapshot) float64
}

func newTarpMetric(name, help string, valueType prometheus.ValueType, value func(tarpSnapshot) float64) tarpMetric {
	return tarpMetric{prometheus.NewDesc(name, help, nil, nil), valueType, value}
}

const (
	gauge   = prometheus.GaugeValue
	counter = prometheus.CounterValue
)

var tarpCommitPhases = prometheus.NewDesc(
	"tarp_commit_phase_duration_seconds",
	"Time spent in Tarp foreground commit phases by write path and outcome.",
	[]string{"phase", "path", "outcome"}, nil,
)

var tarpMetrics = []tarpMetric{
	newTarpMetric("flashlight_storage_fenced", "Whether the Flashlight storage handle refuses database requests until restart.", gauge, func(s tarpSnapshot) float64 {
		if s.fenced {
			return 1
		}
		return 0
	}),
	newTarpMetric("tarp_live_keys", "Keys in the live index.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.LiveKeys)
	}),
	newTarpMetric("tarp_live_record_bytes", "Encoded bytes in the latest records for all live keys.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.LiveRecordBytes)
	}),
	newTarpMetric("tarp_selected_segments", "Selected DATA segments, including the active log.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.SelectedSegments)
	}),
	newTarpMetric("tarp_selected_data_bytes", "Committed bytes in the selected DATA segments.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.SelectedDataBytes)
	}),
	newTarpMetric("tarp_obsolete_put_bytes", "Superseded or deleted Put record bytes in selected DATA.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.ObsoletePutBytes)
	}),
	newTarpMetric("tarp_tombstone_bytes", "Encoded Delete record bytes in selected DATA.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.TombstoneBytes)
	}),
	newTarpMetric("tarp_cache_used_bytes", "Logical bytes charged to the value cache.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.ValueCache.UsedBytes)
	}),
	newTarpMetric("tarp_cache_limit_bytes", "Effective logical byte budget for the value cache.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.ValueCache.LimitBytes)
	}),
	newTarpMetric("tarp_cache_hits_total", "Live key lookups served by the value cache since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.ValueCache.Hits)
	}),
	newTarpMetric("tarp_cache_misses_total", "Live key lookups missing from the value cache since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.ValueCache.Misses)
	}),
	newTarpMetric("tarp_cache_evictions_total", "Value cache capacity evictions since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.ValueCache.Evictions)
	}),
	newTarpMetric("tarp_missing_keys_total", "Key lookups absent from the live index since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.MissingKeyLookups)
	}),
	newTarpMetric("tarp_apply_commits_total", "Nonempty foreground batches published since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.WriteCommits)
	}),
	newTarpMetric("tarp_applied_records_total", "Put and Delete records published since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.WrittenRecords)
	}),
	newTarpMetric("tarp_compaction_pending_reclaim_bytes", "Estimated DATA savings in segments eligible for automatic compaction.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.PendingReclaimDataBytes)
	}),
	newTarpMetric("tarp_compaction_write_reserve_bytes", "Write admission reserve at the latest Tarp filesystem space sample.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.WriteReserveBytes)
	}),
	newTarpMetric("tarp_compaction_pinned_retired_bytes", "Retired DATA bytes still referenced at the last retirement sweep.", gauge, func(s tarpSnapshot) float64 {
		return float64(s.PinnedRetiredDataBytes)
	}),
	newTarpMetric("tarp_compaction_unlinked_bytes_total", "Logical bytes in files unlinked by automatic compaction since open.", counter, func(s tarpSnapshot) float64 {
		return float64(s.UnlinkedBytes)
	}),
	newTarpMetric("tarp_compaction_last_error", "Whether the latest automatic compaction status reports an error.", gauge, func(s tarpSnapshot) float64 {
		if s.LastError != nil {
			return 1
		}
		return 0
	}),
}

type tarpCollector struct {
	source tarpStatsSource
}

func (m *Metrics) RegisterTarp(source tarpStatsSource) {
	m.registry.MustRegister(tarpCollector{source: source})
}

func (c tarpCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, metric := range tarpMetrics {
		ch <- metric.desc
	}
	ch <- tarpCommitPhases
}

func (c tarpCollector) Collect(ch chan<- prometheus.Metric) {
	snapshot := tarpSnapshot{
		Stats:                c.source.Stats(),
		AutoCompactionStatus: c.source.AutoCompactionStatus(),
		fenced:               c.source.Fenced(),
	}
	for _, metric := range tarpMetrics {
		ch <- prometheus.MustNewConstMetric(metric.desc, metric.valueType, metric.value(snapshot))
	}
	commits := c.source.CommitStats()
	for _, series := range commits.Series {
		buckets := make(map[float64]uint64, len(commits.Bounds))
		for i, bound := range commits.Bounds {
			buckets[bound.Seconds()] = series.Buckets[i]
		}
		ch <- prometheus.MustNewConstHistogram(tarpCommitPhases, series.Count,
			float64(series.TotalNanoseconds)/float64(time.Second), buckets, series.Phase, series.Path, series.Outcome)
	}
}
