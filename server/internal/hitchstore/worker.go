package hitchstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/governor"
	"github.com/anaregdesign/flashlight/server/internal/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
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

// Managed processes already inspect the whole assignment vector.
func (s *Store) sampleStatic(ctx context.Context, m messaging, h hitch.Subscription) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			state, err := m.Inspect(ctx, h)
			if err == nil && bytes.Equal(state.GetIncarnation(), h.ClusterIncarnation) {
				s.telemetry.InspectAt(h.Partition, state, time.Now())
			}
		}
	}
}

// RunProjection owns a single partition. Only Hitch persists delivery progress.
func (s *Store) RunProjection(ctx context.Context, sub document.Subscription) error {
	if sub.Group != document.ProjectionGroup {
		return document.ErrInvalidArgument
	}
	if sub.ClusterIncarnation == "" && s.telemetry != nil {
		s.telemetry.Owned(sub.Partition, true)
		defer s.telemetry.Owned(sub.Partition, false)
	}
	pin := sub.ClusterIncarnation
	backoff := time.Second
	for ctx.Err() == nil {
		err := s.projectStream(ctx, sub, &pin, &backoff)
		decision := classify(err)
		if decision >= terminal {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if decision != retry {
			return err
		}
		delay := jitter(backoff)
		slog.Warn("projection deferred", "partition", sub.Partition, "delay", delay, "error", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
			s.telemetry.Retry()
		}
		backoff = min(10*time.Second, backoff*2)
	}
	return nil
}

type projectionFrame struct {
	document.Delivery
	size uint32
	err  error
}

func (s *Store) projectStream(ctx context.Context, sub document.Subscription, pin *string, backoff *time.Duration) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m, h, stream, err := s.openStream(ctx, sub, nil, pin)
	if err != nil {
		return err
	}
	if sub.ClusterIncarnation == "" && s.telemetry != nil {
		var sampler sync.WaitGroup
		sampler.Go(func() { s.sampleStatic(ctx, m, h) })
		defer func() { cancel(); sampler.Wait() }()
	}
	frames := make(chan projectionFrame, projectionRanges)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			d, err := stream.Receive()
			var f projectionFrame
			switch {
			case errors.Is(err, hitch.ErrOffsetExpired):
				f.err = fmt.Errorf("expired projection cursor: %w", err)
			case err != nil:
				f.err = projectionDeliveryError(err)
			default:
				f.Delivery, f.err = s.decodeDelivery(sub, d, false, true)
				if f.err == nil {
					if len(f.Changes) == 0 {
						continue
					}
					f.size = d.OutstandingBytes
				}
			}
			select {
			case frames <- f:
			case <-ctx.Done():
				return
			}
			if f.err != nil {
				return
			}
		}
	}()
	defer func() { cancel(); stream.Close(); <-stopped }()
	var acked uint64
	for {
		var f projectionFrame
		select {
		case f = <-frames:
		case <-ctx.Done():
			return ctx.Err()
		}
		wave := projectionWave{}
	collect:
		for {
			if err := wave.add(f, acked); err != nil {
				return err
			}
			if wave.events > s.projectionCredit() {
				return errors.New("projection exceeds configured event credit")
			}
			if len(wave.tokens) == projectionRanges {
				break
			}
			// Drain only ranges already present. Never wait for a larger batch.
			select {
			case f = <-frames:
			default:
				break collect
			}
		}
		if len(wave.tokens) == 0 {
			continue
		}
		if err := s.projectKeys(ctx, wave.keys); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		next, err := m.AckCompleted(ctx, h, wave.tokens)
		if err != nil {
			return projectionDeliveryError(err)
		}
		if next != wave.end {
			return errors.New("unexpected projection acknowledgment offset")
		}
		s.telemetry.Ack(sub.Partition, wave.events)
		acked = next
		*backoff = time.Second
	}
}

// We only submit complete prefixes. The SDK may replay an outstanding range
// while an ACK is in transit. An old token never authorizes a different range.
type projectionWave struct {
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

// Distinct batches may finish in any order. Join all started work, including
// an uncertain Apply in another batch, before returning or releasing a lease.
func (s *Store) projectKeys(ctx context.Context, keys []document.Key) error {
	seen := make(map[document.Key]bool, len(keys))
	unique := keys[:0]
	for _, key := range keys {
		if !seen[key] && s.projects(key.Collection) {
			seen[key] = true
			unique = append(unique, key)
		}
	}
	var wg sync.WaitGroup
	var failures [projectionRanges]error
	i := 0
	if len(unique) > s.projectionCredit() {
		return errors.New("projection exceeded wave size")
	}
	for batch := range slices.Chunk(unique, s.gate.BatchKeys()) {
		slot := i
		i++
		wg.Go(func() { failures[slot] = s.projectBatch(ctx, batch) })
	}
	wg.Wait()
	var worst error
	for _, err := range failures {
		if classify(err) > classify(worst) {
			worst = err
		}
	}
	return worst
}

// A guard conflict leaves the assignment and its other successful batches
// intact. Release the process-wide slot between rounds and bound contention
// recovery to one second of the 30-second assignment. Never resubmit an
// uncertain transaction. A later delivery re-reads the committed images.
func (s *Store) projectBatch(ctx context.Context, batch []document.Key) error {
	until := time.Now().Add(time.Second)
	for delay := time.Millisecond; ; delay *= 2 {
		err := s.reconcileBatch(ctx, batch)
		if !errors.Is(err, document.ErrConflict) || classify(err) != retry || time.Until(until) <= delay {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(jitter(delay)):
			s.telemetry.Retry()
		}
	}
}
