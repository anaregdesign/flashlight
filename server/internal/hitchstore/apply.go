package hitchstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const applyAttempts = 3

func checkedRecord(key []byte, record *kv.Record) *kv.Check {
	if record == nil {
		return &kv.Check{Key: key, Condition: &kv.Check_Existence{Existence: kv.Existence_EXISTENCE_ABSENT}}
	}
	return &kv.Check{Key: key, Condition: &kv.Check_Revision{Revision: record.GetRevision()}}
}

func (s *Store) Apply(ctx context.Context, operations []document.Operation) (*document.UpdateTime, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case s.mutation <- struct{}{}:
		defer func() { <-s.mutation }()
	}

	keys := make([][]byte, 0, len(operations)+1)
	hasPut := false
	for _, op := range operations {
		keys = append(keys, storageKey(op.Key))
		hasPut = hasPut || op.Kind == document.Put
	}
	if hasPut {
		keys = append(keys, clockKey)
	}
	for range applyAttempts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		request, stamp, err := s.prepare(ctx, operations, keys, hasPut)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		started := time.Now()
		result, err := s.space.Apply(ctx, request)
		outcome := "not_applied"
		switch {
		case errors.Is(err, hitch.ErrUnknownCommit), err == nil && result.GetApplied() == nil && result.GetConditionFailed() == nil:
			outcome = "unknown"
		case err == nil && result.GetApplied() != nil:
			outcome = "committed"
		}
		if s.observer != nil {
			s.observer.ObserveHitchCommit(time.Since(started), outcome)
		}
		switch {
		case outcome == "unknown":
			return nil, errors.Join(document.ErrUnknownCommit, err)
		case outcome == "committed":
			return stamp, nil
		case err == nil && result.GetConditionFailed() != nil, errors.Is(err, hitch.ErrTransactionConflict):
			// A mismatched observation or explicit transaction conflict is
			// definitive. Read again and re-evaluate the caller's conditions.
		default:
			return nil, storageError(err)
		}
	}
	return nil, fmt.Errorf("Hitch transaction could not validate its observations: %w", document.ErrConflict)
}

func (s *Store) prepare(ctx context.Context, operations []document.Operation, keys [][]byte, hasPut bool) (*kv.ApplyRequest, *document.UpdateTime, error) {
	results, err := s.space.BatchGetKeys(ctx, keys)
	if err != nil {
		return nil, nil, storageError(err)
	}
	if len(results) != len(keys) {
		return nil, nil, errors.New("incomplete Hitch Apply preparation")
	}
	request := &kv.ApplyRequest{Keyspace: s.space.Name(), Checks: make([]*kv.Check, 0, len(keys))}
	for i, key := range keys {
		record := results[i].GetRecord()
		if record != nil && len(record.GetRevision()) == 0 {
			return nil, nil, errors.New("missing Hitch revision during Apply preparation")
		}
		request.Checks = append(request.Checks, checkedRecord(key, record))
	}
	var stamp *document.UpdateTime
	if hasPut {
		highWater, err := decodeClock(results[len(operations)].GetRecord())
		if err != nil {
			return nil, nil, err
		}
		assigned, err := nextTime(s.now(), highWater)
		if err != nil {
			return nil, nil, err
		}
		stamp = &assigned
	}
	for i, op := range operations {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		var current *document.Document
		var updated, created document.UpdateTime
		var previous *flashlightv1.MapValue
		if record := results[i].GetRecord(); record != nil {
			current, err = decodeRecord(record, op.Key, keys[i])
			if err != nil {
				return nil, nil, err
			}
			updated = document.UpdateTime(current.UpdateTime.AsTime().UnixMicro())
			created = document.UpdateTime(current.CreateTime.AsTime().UnixMicro())
			previous = &flashlightv1.MapValue{Fields: current.Fields}
		}
		if err := op.Check(updated, current != nil); err != nil {
			return nil, nil, err
		}
		switch op.Kind {
		case document.Check:
			continue
		case document.Delete:
			if current != nil {
				request.Mutations = append(request.Mutations, hitch.DeleteMutation(keys[i]))
				if err := s.updateIndexes(request, op.Key, previous, nil, nil); err != nil {
					return nil, nil, err
				}
			}
		case document.Put:
			body := op.Body
			if op.UpdateMask != nil {
				body, err = op.UpdateMask.Merge(previous, op.Body)
				if err != nil {
					return nil, nil, err
				}
				if err := document.ValidateBody(body); err != nil {
					return nil, nil, fmt.Errorf("invalid merged document body: %w", err)
				}
			}
			if current == nil {
				created = *stamp
			}
			value, err := encodeDocument(op.Key, created, *stamp, body)
			if err != nil {
				return nil, nil, err
			}
			request.Mutations = append(request.Mutations, hitch.PutMutation(keys[i], value))
			if err := s.updateIndexes(request, op.Key, previous, body, value); err != nil {
				return nil, nil, err
			}
		}
	}
	if stamp != nil {
		request.Mutations = append(request.Mutations, hitch.PutMutation(clockKey, binary.BigEndian.AppendUint64(nil, uint64(*stamp))))
	}
	if err := validateBatch(request); err != nil {
		return nil, nil, err
	}
	return request, stamp, nil
}

func (s *Store) updateIndexes(request *kv.ApplyRequest, key document.Key, oldBody, newBody *flashlightv1.MapValue, value []byte) error {
	for _, idx := range s.indexes[key.Collection] {
		oldKey, err := idx.entryKey(oldBody, key.ID)
		if err != nil {
			return fmt.Errorf("invalid previous index entry: %v", err)
		}
		newKey, err := idx.entryKey(newBody, key.ID)
		if err != nil {
			return err
		}
		if oldKey != nil && !slices.Equal(oldKey, newKey) {
			request.Mutations = append(request.Mutations, hitch.DeleteMutation(oldKey))
		}
		// Refresh the covering record even when the indexed tuple is unchanged.
		if newKey != nil {
			request.Mutations = append(request.Mutations, hitch.PutMutation(newKey, value))
		}
	}
	return nil
}
