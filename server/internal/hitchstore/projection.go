package hitchstore

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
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
	for range applyAttempts {
		if err := ctx.Err(); err != nil {
			return err
		}
		req := &kv.ApplyRequest{Keyspace: s.space.Name()}
		changes, err := s.projectImage(ctx, key, req)
		if err != nil {
			return err
		}
		var arithmeticErr error
		if len(changes) > 0 {
			keys := make([][]byte, len(changes))
			for i, change := range changes {
				keys[i] = change.key
			}
			counts, err := s.observeProjection(ctx, req, keys)
			if err != nil {
				return err
			}
			if arithmeticErr = applyCountChanges(req, changes, counts); arithmeticErr != nil {
				// A concurrent worker can remove a contribution between the two
				// reads. Validate the cut before reporting invalid arithmetic.
				req.Mutations = nil
			}
		}
		if err := validateBatch(req); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := s.space.Apply(ctx, req)
		switch {
		case errors.Is(err, hitch.ErrUnknownCommit):
			return storageError(err)
		case errors.Is(err, hitch.ErrTransactionConflict):
			continue
		case err != nil:
			return storageError(err)
		case result.GetConditionFailed() != nil:
			continue
		case result.GetApplied() != nil:
			return arithmeticErr
		default:
			return document.ErrUnknownCommit
		}
	}
	return fmt.Errorf("projection changed during validation: %w", document.ErrConflict)
}

// BatchGetKeys may mix cuts. Every input, including a missing row, must be
// checked together in the same Apply that publishes the new projection.
func (s *Store) observeProjection(ctx context.Context, req *kv.ApplyRequest, keys [][]byte) ([]*kv.BatchGetResult, error) {
	results, err := s.space.BatchGetKeys(ctx, keys)
	if err != nil {
		return nil, storageError(err)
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

type countChange struct {
	key       []byte
	increment bool
}

func (s *Store) projectImage(ctx context.Context, key document.Key, req *kv.ApplyRequest) ([]countChange, error) {
	primary := storageKey(key)
	shadow := bytes.Clone(primary)
	shadow[0] = shadowPrefix
	images, err := s.observeProjection(ctx, req, [][]byte{primary, shadow})
	if err != nil {
		return nil, err
	}
	source, saved := images[0].GetRecord(), images[1].GetRecord()
	row, err := decodeRow(source, key, primary)
	if err != nil {
		return nil, err
	}
	var old, current *pb.MapValue
	if saved != nil {
		doc, err := decodeRecord(saved, key, shadow)
		if err != nil {
			return nil, err
		}
		old = &pb.MapValue{Fields: doc.Fields}
	}
	if row.live == nil {
		if saved == nil {
			return nil, nil
		}
		req.Mutations = append(req.Mutations, hitch.DeleteMutation(shadow))
	} else {
		if bytes.Equal(source.Value, saved.GetValue()) {
			return nil, nil
		}
		current = &pb.MapValue{Fields: row.live.Fields}
		req.Mutations = append(req.Mutations, hitch.PutMutation(shadow, source.Value))
	}
	var changes []countChange
	for _, idx := range s.indexes[key.Collection] {
		if !idx.definition.Async {
			continue
		}
		from, err := idx.entryKey(old, key.ID)
		if err != nil {
			return nil, err
		}
		to, err := idx.entryKey(current, key.ID)
		if err != nil {
			return nil, err
		}
		moved := !bytes.Equal(from, to)
		if from != nil && moved {
			req.Mutations = append(req.Mutations, hitch.DeleteMutation(from))
			if idx.definition.Count {
				changes = append(changes, countChange{key: countKey(from, key.ID)})
			}
		}
		if to != nil {
			// The payload and timestamps can change even for a stable tuple.
			req.Mutations = append(req.Mutations, hitch.PutMutation(to, source.Value))
			if idx.definition.Count && moved {
				changes = append(changes, countChange{key: countKey(to, key.ID), increment: true})
			}
		}
	}
	return changes, nil
}

func countKey(entry []byte, id string) []byte {
	key := bytes.Clone(entry[:len(entry)-len(id)])
	key[0] = countPrefix
	return key
}

func decodeCount(record *kv.Record, key []byte) (uint64, error) {
	if record == nil {
		return 0, nil
	}
	if !bytes.Equal(record.Key, key) || len(record.Value) != 8 || binary.BigEndian.Uint64(record.Value) == 0 {
		return 0, errors.New("invalid materialized count")
	}
	return binary.BigEndian.Uint64(record.Value), nil
}

func applyCountChanges(req *kv.ApplyRequest, changes []countChange, results []*kv.BatchGetResult) error {
	for i, change := range changes {
		count, err := decodeCount(results[i].GetRecord(), change.key)
		if err != nil {
			return err
		}
		if change.increment {
			if count == math.MaxUint64 {
				return fmt.Errorf("materialized count overflow: %w", document.ErrResourceLimit)
			}
			count++
		} else {
			if count == 0 {
				return errors.New("materialized count underflow")
			}
			count--
		}
		if count == 0 {
			req.Mutations = append(req.Mutations, hitch.DeleteMutation(change.key))
		} else {
			req.Mutations = append(req.Mutations, hitch.PutMutation(change.key, binary.BigEndian.AppendUint64(nil, count)))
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
	result, err := s.space.Get(ctx, &kv.GetRequest{Key: key})
	if err != nil {
		return 0, storageError(err)
	}
	if result == nil {
		return 0, errors.New("missing Hitch count response")
	}
	return decodeCount(result.GetRecord(), key)
}

// Rebuild sweeps the primary namespace, including deletion markers. Each
// document is re-read under guards because scan pages can span different cuts.
func (s *Store) Rebuild(ctx context.Context) error {
	for collection := range s.indexes {
		if !s.projects(collection) {
			continue
		}
		prefix := collectionPrefix(collection)
		scan := &kv.ScanRequest{Range: &kv.KeyRange{Start: prefix, End: prefixEnd(prefix)}, Limit: 8}
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			page, err := s.space.Scan(ctx, scan)
			if err != nil {
				return storageError(err)
			}
			if page == nil {
				return errors.New("missing projection scan page")
			}
			for _, entry := range page.Records {
				key, err := decodePrimaryKey(entry.GetKey())
				if err != nil || key.Collection != collection {
					return errors.New("invalid projection scan key")
				}
				if err := s.Reconcile(ctx, key); err != nil {
					return err
				}
			}
			if len(page.NextPageToken) == 0 {
				break
			}
			if bytes.Equal(scan.PageToken, page.NextPageToken) {
				return errors.New("projection scan did not advance")
			}
			scan.PageToken = page.NextPageToken
		}
	}
	return nil
}
