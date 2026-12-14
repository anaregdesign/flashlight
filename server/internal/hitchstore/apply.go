package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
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
	if len(operations) == 0 {
		return nil, document.ErrInvalidArgument
	}
	if err := s.claims.acquire(ctx, operations); err != nil {
		return nil, err
	}
	defer s.claims.release(operations)

	keys := make([][]byte, len(operations))
	for i, op := range operations {
		keys[i] = storageKey(op.Key)
	}
	for attempt := range applyAttempts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		request, stamp, err := s.prepare(ctx, operations, keys, attempt == 0)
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
			s.recent.remember(request.Mutations, result.GetApplied().GetRevision())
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

func (s *Store) prepare(ctx context.Context, operations []document.Operation, keys [][]byte, first bool) (*kv.ApplyRequest, *document.UpdateTime, error) {
	if first {
		if recent := s.recent.take(keys); recent != nil {
			// Hitch will validate every revision on submission. A local error
			// has no such proof, so only a fresh read may decide it.
			req, stamp, err := s.plan(ctx, operations, keys, recent)
			if err == nil {
				return req, stamp, nil
			}
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
	}
	results, err := s.space.BatchGetKeys(ctx, keys)
	if err != nil {
		return nil, nil, storageError(err)
	}
	if len(results) != len(keys) {
		return nil, nil, errors.New("incomplete Hitch Apply preparation")
	}
	return s.plan(ctx, operations, keys, results)
}

func (s *Store) plan(ctx context.Context, operations []document.Operation, keys [][]byte, results []*kv.BatchGetResult) (*kv.ApplyRequest, *document.UpdateTime, error) {
	request := &kv.ApplyRequest{
		Keyspace:  s.space.Name(),
		Checks:    make([]*kv.Check, 0, len(keys)),
		Mutations: make([]*kv.Mutation, 0, len(keys)),
	}
	// Decode each observation once. Only Put targets constrain the shared
	// timestamp. Checks and Deletes can refer to exhausted keys.
	rows := make([]documentRow, len(operations))
	hasPut, prior := false, initialUpdateTime
	for i, op := range operations {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		record := results[i].GetRecord()
		if record != nil && len(record.GetRevision()) == 0 {
			return nil, nil, errors.New("missing Hitch revision during Apply preparation")
		}
		row, err := decodeRow(record, op.Key, keys[i])
		if err != nil {
			return nil, nil, err
		}
		if err := op.Check(row.last, row.live != nil); err != nil {
			return nil, nil, err
		}
		rows[i] = row
		request.Checks = append(request.Checks, checkedRecord(keys[i], record))
		if op.Kind == document.Put {
			hasPut = true
			prior = max(prior, row.last)
		}
	}
	var stamp *document.UpdateTime
	if hasPut {
		assigned, err := nextTime(s.now(), prior)
		if err != nil {
			return nil, nil, err
		}
		stamp = &assigned
	}
	for i, op := range operations {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		current := rows[i].live
		var previous *pb.MapValue
		if current != nil {
			previous = &pb.MapValue{Fields: current.Fields}
		}
		switch op.Kind {
		case document.Check:
			continue
		case document.Delete:
			if current != nil {
				request.Mutations = append(request.Mutations, hitch.PutMutation(keys[i], deletionMarker(rows[i].last)))
				if err := s.updateIndexes(request, op.Key, previous, nil, nil); err != nil {
					return nil, nil, err
				}
			}
		case document.Put:
			body := op.Body
			if op.UpdateMask != nil {
				var err error
				body, err = op.UpdateMask.Merge(previous, op.Body)
				if err != nil {
					return nil, nil, err
				}
				if err := document.ValidateBody(body); err != nil {
					return nil, nil, fmt.Errorf("invalid merged document body: %w", err)
				}
			}
			created := *stamp
			if current != nil {
				created = document.UpdateTime(current.CreateTime.AsTime().UnixMicro())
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
	if err := validateBatch(request); err != nil {
		return nil, nil, err
	}
	return request, stamp, nil
}

func (s *Store) updateIndexes(request *kv.ApplyRequest, key document.Key, oldBody, newBody *pb.MapValue, value []byte) error {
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
