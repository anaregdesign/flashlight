package main

import (
	"context"
	"errors"
	"math"
	"math/bits"
	"time"

	"connectrpc.com/connect"
)

type report struct {
	Scenario                string                     `json:"scenario"`
	Collection              string                     `json:"collection"`
	Workers                 int                        `json:"workers"`
	Documents               int                        `json:"documents"`
	PayloadBytes            int                        `json:"payload_bytes"`
	BatchSize               int                        `json:"batch_size"`
	PageSize                int                        `json:"page_size"`
	HotKeys                 int                        `json:"hot_keys"`
	QueryWritePercent       int                        `json:"query_write_percent"`
	BatchMissingPercent     int                        `json:"batch_missing_percent"`
	BatchDuplicatePercent   int                        `json:"batch_duplicate_percent"`
	BatchProjected          bool                       `json:"batch_projected"`
	ExportRangeDocuments    int                        `json:"export_range_documents"`
	ExportProjected         bool                       `json:"export_projected"`
	TransactionConcurrency  int                        `json:"transaction_concurrency,omitempty"`
	ResponseGzip            bool                       `json:"response_gzip"`
	Seed                    uint64                     `json:"seed"`
	StartedAt               time.Time                  `json:"started_at"`
	FinishedAt              time.Time                  `json:"finished_at"`
	TargetSeconds           float64                    `json:"target_seconds"`
	ElapsedSeconds          float64                    `json:"elapsed_seconds"`
	Attempts                int64                      `json:"attempts"`
	Successes               int64                      `json:"successes"`
	Operations              map[string]operationReport `json:"operations"`
	ClientProcessCPUSeconds *float64                   `json:"client_process_cpu_seconds,omitempty"`
	ResponseBodyBytes       map[string]uint64          `json:"response_body_bytes"`
}

type operationReport struct {
	Attempts                      int64            `json:"attempts"`
	Successes                     int64            `json:"successes"`
	ErrorsByCode                  map[string]int64 `json:"errors_by_code"`
	FirstError                    string           `json:"first_error,omitempty"`
	OperationsPerSecond           float64          `json:"operations_per_second"`
	SuccessfulOperationsPerSecond float64          `json:"successful_operations_per_second"`
	DocumentsRead                 int64            `json:"documents_read"`
	DocumentsWritten              int64            `json:"documents_written"`
	TransactionCallbacks          int64            `json:"transaction_callbacks,omitempty"`
	LatencySeconds                latencyReport    `json:"latency_seconds"`
}

type latencyReport struct {
	Mean float64 `json:"mean"`
	P50  float64 `json:"p50"`
	P95  float64 `json:"p95"`
	P99  float64 `json:"p99"`
	Max  float64 `json:"max"`
}

type opStats struct {
	attempts  int64
	successes int64
	read      int64
	written   int64
	callbacks int64
	errors    map[string]int64
	firstErr  string
	seconds   float64
	max       time.Duration
	histogram latencyHistogram
}

func newReport(c options, duration time.Duration) report {
	documents := c.documents
	if c.scenario == "batch-ingest" {
		documents = 0
	}
	return report{
		Scenario: c.scenario, Collection: c.collection, Workers: c.workers, Documents: documents,
		PayloadBytes: c.payloadBytes, BatchSize: c.batchSize, PageSize: c.pageSize, HotKeys: c.hotKeys,
		QueryWritePercent: c.queryWritePercent, BatchMissingPercent: c.batchMissing,
		BatchDuplicatePercent: c.batchDuplicate, BatchProjected: c.batchProjected,
		ExportRangeDocuments: c.exportRange, ExportProjected: c.exportProjected,
		TransactionConcurrency: c.txConcurrency, ResponseGzip: c.responseGzip, Seed: c.seed, TargetSeconds: duration.Seconds(),
		Operations: make(map[string]operationReport),
	}
}

func (r *report) aggregate(workers []worker) {
	combined := make(map[string]*opStats)
	for _, worker := range workers {
		for name, workerStats := range worker.stats {
			if combined[name] == nil {
				combined[name] = &opStats{errors: make(map[string]int64)}
			}
			combined[name].merge(workerStats)
		}
	}
	for name, stats := range combined {
		r.Attempts += stats.attempts
		r.Successes += stats.successes
		r.Operations[name] = operationReport{
			Attempts:                      stats.attempts,
			Successes:                     stats.successes,
			ErrorsByCode:                  stats.errors,
			FirstError:                    stats.firstErr,
			OperationsPerSecond:           float64(stats.attempts) / r.ElapsedSeconds,
			SuccessfulOperationsPerSecond: float64(stats.successes) / r.ElapsedSeconds,
			DocumentsRead:                 stats.read,
			DocumentsWritten:              stats.written,
			TransactionCallbacks:          stats.callbacks,
			LatencySeconds: latencyReport{
				Mean: stats.seconds / float64(stats.attempts),
				P50:  stats.percentile(0.50),
				P95:  stats.percentile(0.95),
				P99:  stats.percentile(0.99),
				Max:  stats.max.Seconds(),
			},
		}
	}
}

func (s *opStats) record(duration time.Duration, read, written, callbacks int, err error) {
	s.attempts++
	s.read += int64(read)
	s.written += int64(written)
	s.callbacks += int64(callbacks)
	s.seconds += duration.Seconds()
	s.max = max(s.max, duration)
	s.histogram.add(duration)
	if err == nil {
		s.successes++
		return
	}
	if s.errors == nil {
		s.errors = make(map[string]int64)
		s.firstErr = err.Error()
	}
	code := connect.CodeOf(err)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	}
	s.errors[code.String()]++
}

func (s *opStats) merge(other *opStats) {
	s.attempts += other.attempts
	s.successes += other.successes
	s.read += other.read
	s.written += other.written
	s.callbacks += other.callbacks
	s.seconds += other.seconds
	s.max = max(s.max, other.max)
	for i, count := range other.histogram {
		s.histogram[i] += count
	}
	for code, count := range other.errors {
		s.errors[code] += count
	}
	if s.firstErr == "" {
		s.firstErr = other.firstErr
	}
}

// Split every power-of-two latency range into 16 buckets. Reporting upper
// bounds gives a percentile error of at most 6.25% without retaining samples.
const (
	latencyBucketBits = 4
	latencyBuckets    = 1 << latencyBucketBits
)

type latencyHistogram [1 + 63*latencyBuckets]int64

func (h *latencyHistogram) add(duration time.Duration) {
	if duration <= 0 {
		h[0]++
		return
	}
	nanos := uint64(duration)
	exponent := bits.Len64(nanos) - 1
	base := uint64(1) << exponent
	var offset uint64
	if exponent >= latencyBucketBits {
		offset = (nanos - base) >> (exponent - latencyBucketBits)
	} else {
		offset = (nanos - base) << (latencyBucketBits - exponent)
	}
	h[1+exponent*latencyBuckets+int(offset)]++
}

func (s *opStats) percentile(quantile float64) float64 {
	remaining := int64(math.Ceil(quantile * float64(s.attempts)))
	for i, count := range s.histogram {
		remaining -= count
		if remaining <= 0 {
			return min(latencyUpperBound(i), s.max).Seconds()
		}
	}
	return s.max.Seconds()
}

func latencyUpperBound(index int) time.Duration {
	if index == 0 {
		return 0
	}
	exponent, offset := (index-1)/latencyBuckets, (index-1)%latencyBuckets
	base := time.Duration(1) << exponent
	if exponent < latencyBucketBits {
		return base + time.Duration(offset>>(latencyBucketBits-exponent))
	}
	width := base >> latencyBucketBits
	return base + time.Duration(offset)*width + (width - 1)
}
