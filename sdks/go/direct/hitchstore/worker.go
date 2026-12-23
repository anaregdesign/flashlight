package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
)

const (
	projectionRanges      = 4
	projectionEvents      = 64
	projectionBytes       = 256 << 10
	projectionConcurrency = 4
	projectionBatch       = projectionEvents / projectionConcurrency
)

// CollectionPrefix is the exact encoded prefix of one collection's primaries.
func CollectionPrefix(collection string) []byte { return collectionPrefix(collection) }

// ProjectionFeed returns the manifest scope for worker assignment.
func (s *Store) ProjectionFeed() (string, uint32) {
	if s.feed != nil {
		for _, c := range s.feed.Collections {
			if s.projects(c) {
				return s.feed.Topic, s.feed.Partitions
			}
		}
	}
	return "", 0
}

// ConfigureProjection installs the process-wide gate and telemetry before
// the first worker starts. Serving handles never start background tasks.
func (s *Store) ConfigureProjection(gate *governor.Gate, m *operations.Metrics) {
	s.gate, s.telemetry = gate, m
}

func (s *Store) projectionCredit() int { return projectionRanges * s.gate.BatchKeys() }

type projectionFrame struct {
	document.Delivery
	size uint32
	err  error
}

// We only submit complete prefixes. The SDK may replay an outstanding range
// while an ACK is in transit. An old token never authorizes a different range.
type projectionWave struct {
	epoch  uint64
	end    uint64
	events int
	bytes  uint32
	tokens [][]byte
	starts []uint64
	keys   []document.Key
}

func (w *projectionWave) add(f projectionFrame, acked uint64) error {
	if f.err != nil {
		return f.err
	}
	start := f.Changes[0].Offset
	end := start + uint64(len(f.Changes))
	if end <= acked {
		return nil
	}
	for i, t := range w.tokens {
		if bytes.Equal(t, f.Token) {
			stop := w.end
			if i+1 < len(w.tokens) {
				stop = w.starts[i+1]
			}
			if w.starts[i] != start || end != stop {
				return errors.New("changed projection range")
			}
			return nil
		}
	}
	expected := w.end
	if len(w.tokens) == 0 {
		expected = max(f.Next, acked)
	}
	if start != expected {
		return errors.New("noncontiguous projection range")
	}
	if len(w.tokens) >= projectionRanges || w.events+len(f.Changes) > projectionEvents || f.size > projectionBytes-w.bytes {
		return errors.New("projection exceeds subscription credits")
	}
	w.events += len(f.Changes)
	w.bytes += f.size
	w.starts = append(w.starts, start)
	w.end = end
	w.tokens = append(w.tokens, f.Token)
	for _, c := range f.Changes {
		w.keys = append(w.keys, c.Key)
	}
	return nil
}

// Serial batches run under a single pool credit. A failed batch prevents
// later batches from starting and withholds the entire range's ACK.
func (s *Store) projectKeys(ctx context.Context, keys []document.Key) error {
	return s.projectKeysWithWorker(ctx, keys, false)
}

func (s *Store) projectKeysWithWorker(ctx context.Context, keys []document.Key, useWorker bool) error {
	return s.projectKeysWithAdmission(ctx, keys, useWorker, nil)
}

func (s *Store) projectKeysWithAdmission(ctx context.Context, keys []document.Key, useWorker bool, admission *governor.Admission) error {
	if len(keys) > s.projectionCredit() {
		return errors.New("projection exceeded wave size")
	}
	return s.reconcileBatchWithAdmission(ctx, s.projectionKeys(keys), useWorker, admission)
}

type projectionProgress struct {
	batches [][]document.Key
}

func (s *Store) projectKeysWithProgress(ctx context.Context, keys []document.Key, admission *governor.Admission, progress **projectionProgress) error {
	if *progress == nil {
		if len(keys) > s.projectionCredit() {
			return errors.New("projection exceeded wave size")
		}
		unique := s.projectionKeys(slices.Clone(keys))
		p := &projectionProgress{}
		for batch := range slices.Chunk(unique, s.gate.BatchKeys()) {
			p.batches = append(p.batches, batch)
		}
		*progress = p
	}
	p := *progress
	for len(p.batches) > 0 {
		batch := p.batches[0]
		err := s.reconcileChunkWithAdmission(ctx, batch, true, admission)
		if errors.Is(err, errSubdivide) {
			mid := len(batch) / 2
			p.batches[0] = batch[mid:]
			p.batches = append([][]document.Key{batch[:mid]}, p.batches...)
			continue
		}
		if err != nil {
			return err
		}
		p.batches[0] = nil
		p.batches = p.batches[1:]
	}
	*progress = nil
	return nil
}

func (s *Store) projectionKeys(keys []document.Key) []document.Key {
	seen := make(map[document.Key]bool, len(keys))
	unique := keys[:0]
	for _, key := range keys {
		if !seen[key] && s.projects(key.Collection) {
			seen[key] = true
			unique = append(unique, key)
		}
	}

	return unique
}
