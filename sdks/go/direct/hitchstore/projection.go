package hitchstore

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const (
	shadowPrefix = 4
	countPrefix  = 5
)

func (s *Store) projects(collection string) bool {
	for _, idx := range s.indexes[collection] {
		if idx.definition.Async {
			return true
		}
	}
	return false
}

// Reconcile treats a notification as a hint to reread its key. An old or
// duplicate notification therefore cannot restore its historical payload.
func (s *Store) Reconcile(ctx context.Context, key document.Key) error {
	if !key.Valid() {
		return document.ErrInvalidArgument
	}
	if !s.projects(key.Collection) {
		return nil
	}
	return s.reconcileBatch(ctx, []document.Key{key})
}

// A batch contains distinct keys. A failed size check is local and happens
// before dispatch. Only independent projection work can be subdivided here.
func (s *Store) reconcileBatch(ctx context.Context, keys []document.Key) error {
	return s.reconcileBatchWithWorker(ctx, keys, false)
}

func (s *Store) reconcileBatchWithWorker(ctx context.Context, keys []document.Key, useWorker bool) error {
	return s.reconcileBatchWithAdmission(ctx, keys, useWorker, nil)
}

func (s *Store) reconcileBatchWithAdmission(ctx context.Context, keys []document.Key, useWorker bool, admission *governor.Admission) error {
	for chunk := range slices.Chunk(keys, s.gate.BatchKeys()) {
		if err := s.reconcileChunkWithAdmission(ctx, chunk, useWorker, admission); err != nil {
			return err
		}
	}
	return nil
}

var errSubdivide = errors.New("oversized projection plan")

func (s *Store) reconcileChunk(ctx context.Context, keys []document.Key, useWorker bool) error {
	return s.reconcileChunkWithAdmission(ctx, keys, useWorker, nil)
}

type admissionPending struct{ next time.Time }

func (admissionPending) Error() string { return "projection admission pending" }

func (s *Store) reconcileChunkWithAdmission(ctx context.Context, keys []document.Key, useWorker bool, admission *governor.Admission) error {
	for attempt := range applyAttempts {
		if admission == nil {
			if err := s.gate.Acquire(ctx); err != nil {
				return err
			}
		} else {
			ready, next, err := admission.TryAcquire(ctx)
			if err != nil {
				return err
			}
			if !ready {
				if next.IsZero() {
					next = time.Now().Add(500 * time.Millisecond)
				}
				return admissionPending{next: next}
			}
		}
		if attempt > 0 {
			s.telemetry.Retry()
		}
		s.telemetry.Attempt()
		var err error
		if useWorker {
			ran := false
			result := workerpool.WithWorker(ctx, func(work context.Context) workerpool.Result {
				ran = true
				err = s.reconcileAttempt(work, keys)
				return workerpool.Result{}
			})
			if result.Err != nil {
				err = result.Err
			} else if !ran {
				err = ctx.Err()
				if err == nil {
					err = workerpool.ErrStopped
				}
			}
		} else {
			err = s.reconcileAttempt(ctx, keys)
		}
		conflict := errors.Is(err, document.ErrConflict) && classify(err) == retry
		if admission == nil {
			s.gate.Release(conflict)
		} else {
			admission.Release(conflict)
		}
		switch {
		case classify(err) == uncertain:
			s.telemetry.Unknown()
			return err
		case conflict:
			s.telemetry.Conflict()
			continue
		case errors.Is(err, errSubdivide):
			if admission != nil {
				return errSubdivide
			}
			mid := len(keys) / 2
			if err := s.reconcileChunk(ctx, keys[:mid], useWorker); err != nil {
				return err
			}
			return s.reconcileChunk(ctx, keys[mid:], useWorker)
		default:
			return err
		}
	}
	return fmt.Errorf("projection changed during validation: %w", document.ErrConflict)
}

// Keep the plan and all observation buffers local to a single permit.
func (s *Store) reconcileAttempt(ctx context.Context, keys []document.Key) error {
	req := &hitch.ApplyRequest{Keyspace: s.space.Name()}
	images := make([][]byte, 0, 2*len(keys))
	for _, key := range keys {
		primary := storageKey(key)
		shadow := bytes.Clone(primary)
		shadow[0] = shadowPrefix
		images = append(images, primary, shadow)
	}
	// Bound a full page of maximal document images including framing.
	const pageSize = maxHitchMessage / (maxDocumentRecordBytes + 1024)
	rows := make([]*hitch.BatchGetResult, 0, len(images))
	for page := range slices.Chunk(images, pageSize) {
		records, err := s.observeProjection(ctx, req, page)
		if err != nil {
			return err
		}
		rows = append(rows, records...)
	}
	totals := make(map[string]countDelta)
	for i, key := range keys {
		if err := s.projectImage(key, req, images[2*i], images[2*i+1], rows[2*i].GetRecord(), rows[2*i+1].GetRecord(), totals); err != nil {
			return err
		}
	}
	var arithmeticErr error
	if len(totals) > 0 {
		counters := make([][]byte, 0, len(totals))
		for k := range totals {
			counters = append(counters, []byte(k))
		}
		slices.SortFunc(counters, bytes.Compare)
		counts, err := s.observeProjection(ctx, req, counters)
		if err != nil {
			return err
		}
		if arithmeticErr = applyCountChanges(req, counters, totals, counts); arithmeticErr != nil {
			// Validate the observed cut before reporting invalid arithmetic.
			req.Mutations = nil
		}
	}
	if err := validateBatch(req); err != nil {
		if len(keys) == 1 {
			return err
		}
		return errSubdivide
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := submit(ctx, s.space, req); err != nil {
		if err == errCheckFailed {
			return document.ErrConflict
		}
		return projectionError(err)
	}
	return arithmeticErr
}

// BatchGetKeys may mix cuts. Every input, including a missing row, must be
// checked together in the same Apply that publishes the new projection.
func (s *Store) observeProjection(ctx context.Context, req *hitch.ApplyRequest, keys [][]byte) ([]*hitch.BatchGetResult, error) {
	results, err := s.space.BatchGetKeys(ctx, keys)
	if err != nil {
		// Gateway can lose a multi-shard read view under concurrent writes.
		// No Apply has been sent. Re-admit the entire attempt with fresh guards.
		if errors.Is(err, hitch.ErrReadViewChanged) && !errors.Is(err, hitch.ErrUnknownCommit) {
			return nil, errors.Join(document.ErrConflict, err)
		}
		return nil, projectionError(err)
	}
	if len(results) != len(keys) {
		return nil, errors.New("incomplete projection observations")
	}
	for i, result := range results {
		r := result.GetRecord()
		if result == nil || r != nil && (!bytes.Equal(r.Key, keys[i]) || len(r.Revision) == 0) {
			return nil, errors.New("invalid projection observation")
		}
		req.Checks = append(req.Checks, checkedRecord(keys[i], r))
	}
	return results, nil
}

type countDelta struct{ removed, added uint64 }

func (s *Store) projectImage(key document.Key, req *hitch.ApplyRequest, primary, shadow []byte, source, saved *hitch.Record, totals map[string]countDelta) error {
	row, err := decodeRow(source, key, primary)
	if err != nil {
		return err
	}
	var old, current *pb.MapValue
	if saved != nil {
		doc, err := decodeRecord(saved, key, shadow)
		if err != nil {
			return err
		}
		old = &pb.MapValue{Fields: doc.Fields}
	}
	if row.live == nil {
		if saved == nil {
			return nil
		}
		req.Mutations = append(req.Mutations, hitch.DeleteMutation(shadow))
	} else {
		if bytes.Equal(source.Value, saved.GetValue()) {
			return nil
		}
		current = &pb.MapValue{Fields: row.live.Fields}
		req.Mutations = append(req.Mutations, hitch.PutMutation(shadow, source.Value))
	}

	for _, idx := range s.indexes[key.Collection] {
		if !idx.definition.Async {
			continue
		}
		from, err := idx.entryKey(old, key.ID)
		if err != nil {
			return err
		}
		to, err := idx.entryKey(current, key.ID)
		if err != nil {
			return err
		}
		moved := !bytes.Equal(from, to)
		if from != nil && moved {
			req.Mutations = append(req.Mutations, hitch.DeleteMutation(from))
			if idx.definition.Count {
				k := string(countKey(from, key.ID))
				delta := totals[k]
				delta.removed++
				totals[k] = delta
			}
		}
		if to != nil {
			// The payload and timestamps can change even for a stable tuple.
			req.Mutations = append(req.Mutations, hitch.PutMutation(to, source.Value))
			if idx.definition.Count && moved {
				k := string(countKey(to, key.ID))
				delta := totals[k]
				delta.added++
				totals[k] = delta
			}
		}
	}
	return nil
}

func countKey(entry []byte, id string) []byte {
	key := bytes.Clone(entry[:len(entry)-len(id)])
	key[0] = countPrefix
	return key
}

func decodeCount(record *hitch.Record, key []byte) (uint64, error) {
	if record == nil {
		return 0, nil
	}
	if !bytes.Equal(record.Key, key) || len(record.Value) != 8 || binary.BigEndian.Uint64(record.Value) == 0 {
		return 0, errors.New("invalid materialized count")
	}
	return binary.BigEndian.Uint64(record.Value), nil
}

func applyCountChanges(req *hitch.ApplyRequest, keys [][]byte, totals map[string]countDelta, results []*hitch.BatchGetResult) error {
	for i, k := range keys {
		count, err := decodeCount(results[i].GetRecord(), k)
		if err != nil {
			return err
		}
		delta := totals[string(k)]
		if count < delta.removed {
			return errors.New("materialized count underflow")
		}
		count -= delta.removed
		if delta.added > math.MaxUint64-count {
			return fmt.Errorf("materialized count overflow: %w", document.ErrResourceLimit)
		}
		if delta.removed == delta.added {
			continue
		}
		count += delta.added
		if count == 0 {
			req.Mutations = append(req.Mutations, hitch.DeleteMutation(k))
		} else {
			req.Mutations = append(req.Mutations, hitch.PutMutation(k, binary.BigEndian.AppendUint64(nil, count)))
		}
	}
	return nil
}

// Count returns the current projected cardinality of one complete typed tuple.
func (s *Store) Count(ctx context.Context, q document.Query) (uint64, error) {
	if err := document.ValidateIndexName(q.Collection, q.Index); err != nil {
		return 0, err
	}
	idx, ok := s.indexes[q.Collection][q.Index]
	if !ok || !idx.definition.Count {
		return 0, document.ErrIndexNotReady
	}
	if len(q.EqualPrefix) != len(idx.definition.Fields) || q.NextRange != nil || q.PageSize != 0 || q.PageToken != "" || q.AllowEventual {
		return 0, document.ErrInvalidArgument
	}
	key, err := idx.entryKeyForValues(q.EqualPrefix, "")
	if err != nil {
		return 0, err
	}
	key[0] = countPrefix
	result, err := s.space.Get(ctx, &hitch.GetRequest{Key: key})
	if err != nil {
		return 0, storageError(err)
	}
	if result == nil {
		return 0, errors.New("missing Hitch count response")
	}
	return decodeCount(result.GetRecord(), key)
}
