package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type storageMetrics struct {
	phaseDuration   map[storagePhase]prometheus.Observer
	readWork        *prometheus.CounterVec
	applyGroupStops map[string]prometheus.Counter
	documentRecords prometheus.Counter
	indexRecords    prometheus.Counter
	metadataRecords prometheus.Counter
}

type storagePhase struct {
	operation, phase string
}

func newStorageMetrics(registry prometheus.Registerer) storageMetrics {
	phases := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "flashlight_storage_phase_duration_seconds",
		Help:    "Time spent in a storage phase per call or backfill page, in seconds.",
		Buckets: append([]float64{0.000001, 0.0000025, 0.000005, 0.00001, 0.000025, 0.00005}, latencyBuckets...),
	}, []string{"operation", "phase"})
	phaseDuration := make(map[storagePhase]prometheus.Observer)
	for operation, operationPhases := range map[string][]string{
		"Get":        {"read"},
		"BatchGet":   {"snapshot", "read"},
		"List":       {"snapshot", "scan"},
		"Query":      {"snapshot", "index_scan", "document_read", "value_fetch", "document_decode", "document_validate", "page"},
		"Apply":      {"prepare", "previous_document_read", "index_changes", "record_encode", "pack_commit"},
		"IndexBuild": {"backfill_page"},
	} {
		for _, phase := range operationPhases {
			phaseDuration[storagePhase{operation, phase}] = phases.WithLabelValues(operation, phase)
		}
	}

	readWork := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "flashlight_storage_read_work_total",
		Help: "BatchGet lookup attempts, List decoded candidates including lookahead, or IndexBuild decoded backfill rows.",
	}, []string{"operation"})
	for _, operation := range []string{"BatchGet", "List", "IndexBuild"} {
		readWork.WithLabelValues(operation)
	}

	applyRecords := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "flashlight_storage_apply_records_total",
		Help: "Records submitted to Tarp by Apply commit attempts, by record kind.",
	}, []string{"kind"})
	groupStops := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "flashlight_storage_apply_group_stops_total",
		Help: "Apply groups formed before preparation, by the reason that no more queued requests were included.",
	}, []string{"reason"})
	applyGroupStops := make(map[string]prometheus.Counter)
	for _, reason := range []string{"ineligible", "index_build", "queue_empty", "ineligible_peer", "key_overlap", "limit", "operation_limit", "canceled"} {
		applyGroupStops[reason] = groupStops.WithLabelValues(reason)
	}
	registry.MustRegister(phases, readWork, applyRecords, groupStops)
	return storageMetrics{
		phaseDuration:   phaseDuration,
		readWork:        readWork,
		applyGroupStops: applyGroupStops,
		documentRecords: applyRecords.WithLabelValues("document"),
		indexRecords:    applyRecords.WithLabelValues("index"),
		metadataRecords: applyRecords.WithLabelValues("metadata"),
	}
}

func (m *Metrics) ObserveStoragePhase(operation, phase string, elapsed time.Duration) {
	if observer := m.storage.phaseDuration[storagePhase{operation, phase}]; observer != nil {
		observer.Observe(elapsed.Seconds())
	}
}

func (m *Metrics) ObserveApplyGroupStop(reason string) {
	if counter := m.storage.applyGroupStops[reason]; counter != nil {
		counter.Inc()
	}
}

func (m *Metrics) ObserveStorageReadWork(operation string, rows int) {
	m.storage.readWork.WithLabelValues(operation).Add(float64(rows))
}

func (m *Metrics) ObserveApplyRecords(documents, index, metadata int) {
	m.storage.documentRecords.Add(float64(documents))
	m.storage.indexRecords.Add(float64(index))
	m.storage.metadataRecords.Add(float64(metadata))
}
