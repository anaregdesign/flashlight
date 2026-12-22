package hitchstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const applyAttempts = 3

var errCheckFailed = errors.New("Hitch condition failed")

// Submit once. Only a decision consistent with the physical request can
// authorize success or retry. A live Delete also writes a Put marker.
func submit(ctx context.Context, space Keyspace, req *hitch.ApplyRequest) error {
	result, err := space.Apply(ctx, req)
	if err != nil {
		return err
	}
	if failed := result.GetConditionFailed(); failed != nil {
		if failed.CheckIndex >= uint32(len(req.Checks)) {
			return hitch.ErrUnknownCommit
		}
		return errCheckFailed
	}
	hasPut := slices.ContainsFunc(req.Mutations, func(m *hitch.Mutation) bool {
		_, put := m.GetOperation().(*hitch.Mutation_PutValue)
		return put
	})
	applied := result.GetApplied()
	if applied == nil || (len(applied.Revision) > 0) != hasPut {
		return hitch.ErrUnknownCommit
	}
	return nil
}

func checkedRecord(key []byte, record *hitch.Record) *hitch.Check {
	if record == nil {
		return &hitch.Check{Key: key, Condition: &hitch.Check_Existence{Existence: hitch.Existence_EXISTENCE_ABSENT}}
	}
	return &hitch.Check{Key: key, Condition: &hitch.Check_Revision{Revision: record.GetRevision()}}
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
		if op.ExpireTime != nil && (op.Kind != document.Put || op.UpdateMask != nil || !op.ExpireTime.Valid() || !s.ttlEnabled(op.Key.Collection)) {
			return nil, fmt.Errorf("invalid or disabled Document TTL: %w", document.ErrInvalidArgument)
		}
		keys[i] = storageKey(op.Key)
	}
	for range applyAttempts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		request, stamp, err := s.prepare(ctx, operations, keys)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err = s.commit(ctx, request)
		switch {
		case errors.Is(err, hitch.ErrUnknownCommit):
			return nil, errors.Join(document.ErrUnknownCommit, err)
		case err == nil:
			return stamp, nil
		case err == errCheckFailed, errors.Is(err, hitch.ErrTransactionConflict):
			// A mismatched observation or explicit transaction conflict is
			// definitive. Read again and re-evaluate the caller's conditions.
		default:
			return nil, storageError(err)
		}
	}
	return nil, fmt.Errorf("Hitch transaction could not validate its observations: %w", document.ErrConflict)
}

func (s *Store) commit(ctx context.Context, request *hitch.ApplyRequest) error {
	started := time.Now()
	err := submit(ctx, s.space, request)
	outcome := "not_applied"
	switch {
	case errors.Is(err, hitch.ErrUnknownCommit):
		outcome = "unknown"
	case err == nil:
		outcome = "committed"
	}
	if s.observer != nil {
		s.observer.ObserveHitchCommit(time.Since(started), outcome)
	}
	return err
}

func (s *Store) prepare(ctx context.Context, operations []document.Operation, keys [][]byte) (*hitch.ApplyRequest, *document.UpdateTime, error) {
	results, err := s.space.BatchGetKeys(ctx, keys)
	if err != nil {
		return nil, nil, storageError(err)
	}
	return s.plan(ctx, operations, keys, results)
}

func (s *Store) plan(ctx context.Context, operations []document.Operation, keys [][]byte, results []*hitch.BatchGetResult) (*hitch.ApplyRequest, *document.UpdateTime, error) {
	if len(results) != len(keys) {
		return nil, nil, errors.New("incomplete Hitch Apply preparation")
	}
	request := &hitch.ApplyRequest{Keyspace: s.space.Name(), Checks: make([]*hitch.Check, 0, len(keys))}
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
				s.publish(request, op.Key, keys[i], rows[i].last, true)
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
			expires := op.ExpireTime
			if op.UpdateMask != nil && current.GetExpireTime() != nil {
				deadline := document.UpdateTime(current.ExpireTime.AsTime().UnixMicro())
				expires = &deadline
			}
			value, err := encodeDocument(op.Key, created, *stamp, body, expires)
			if err != nil {
				return nil, nil, err
			}
			request.Mutations = append(request.Mutations, hitch.PutMutation(keys[i], value))
			s.publish(request, op.Key, keys[i], *stamp, false)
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

func (s *Store) updateIndexes(request *hitch.ApplyRequest, key document.Key, oldBody, newBody *pb.MapValue, value []byte) error {
	for _, idx := range s.indexes[key.Collection] {
		if idx.definition.Async {
			// Reject values the projection worker could never encode before committing.
			if _, err := idx.entryKey(newBody, key.ID); err != nil {
				return err
			}
			continue
		}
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
