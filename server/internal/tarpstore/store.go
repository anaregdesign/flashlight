package tarpstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"iter"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

const (
	documentPrefix = 1
	recordVersion  = 1
	recordHeader   = 1 + document.RevisionBytes
)

type ApplyObserver interface {
	ObserveApplyWait(time.Duration)
	ObserveCommit(time.Duration, tarp.Outcome)
}

type Store struct {
	db       *tarp.DB
	apply    func(*tarp.WriteBatch) error
	observer ApplyObserver

	mu     sync.RWMutex
	fenced atomic.Bool
}

func Open(ctx context.Context, dir string) (*Store, error) {
	return OpenWithObserver(ctx, dir, nil)
}

func OpenWithObserver(ctx context.Context, dir string, observer ApplyObserver) (*Store, error) {
	db, err := tarp.OpenContext(ctx, dir, tarp.Options{IndexMode: tarp.IndexBTree})
	if err != nil {
		return nil, err
	}
	return &Store{db: db, apply: db.Apply, observer: observer}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Stats() tarp.Stats {
	return s.db.Stats()
}

func (s *Store) AutoCompactionStatus() tarp.AutoCompactionStatus {
	return s.db.AutoCompactionStatus()
}

// Fenced reports whether this handle refuses database requests until restart.
func (s *Store) Fenced() bool {
	return s.fenced.Load()
}

func (s *Store) Get(ctx context.Context, key document.Key) (document.Document, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.Fenced() {
		return document.Document{}, document.ErrUnavailable
	}
	return s.lookup(ctx, key)
}

func (s *Store) lookup(ctx context.Context, key document.Key) (document.Document, error) {
	raw, err := s.db.GetContext(ctx, storageKey(key))
	if err != nil {
		return document.Document{}, s.storageError(err)
	}
	return decode(key, raw)
}

func (s *Store) Scan(ctx context.Context, collection, afterID string) iter.Seq2[document.Document, error] {
	return func(yield func(document.Document, error) bool) {
		s.mu.RLock()
		if s.Fenced() {
			s.mu.RUnlock()
			yield(document.Document{}, document.ErrUnavailable)
			return
		}
		snapshot, err := s.db.Snapshot()
		s.mu.RUnlock()
		if err != nil {
			yield(document.Document{}, s.storageError(err))
			return
		}
		defer snapshot.Close()

		prefix := collectionPrefix(collection)
		lower, upper := prefix, slices.Clone(prefix)
		upper[len(upper)-1]++
		if afterID != "" {
			// A zero byte sorts after the exact key and before every valid suffix.
			lower = append(append(lower, afterID...), 0)
		}

		for entry, err := range snapshot.ScanRange(ctx, lower, upper) {
			if err != nil {
				yield(document.Document{}, s.storageError(err))
				return
			}
			key := document.Key{Collection: collection, ID: string(entry.Key[len(prefix):])}
			doc, err := decode(key, entry.Value)
			if !yield(doc, err) || err != nil {
				return
			}
		}
	}
}

func (s *Store) Apply(ctx context.Context, operations []document.Operation) ([]document.Revision, error) {
	waitStarted := time.Now()
	s.mu.Lock()
	if s.observer != nil {
		wait := time.Since(waitStarted)
		defer s.observer.ObserveApplyWait(wait)
	}
	defer s.mu.Unlock()
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}

	var batch tarp.WriteBatch
	revisions := make([]document.Revision, 0, len(operations))
	for _, op := range operations {
		current, err := s.lookup(ctx, op.Key)
		if err != nil && !errors.Is(err, document.ErrNotFound) {
			return nil, err
		}
		if err := op.Check(current.Revision, err == nil); err != nil {
			return nil, err
		}

		key := storageKey(op.Key)
		if op.Kind == document.Delete {
			batch.Delete(key)
			continue
		}
		var revision document.Revision
		rand.Read(revision[:])
		batch.Put(key, encode(revision, op.Body))
		revisions = append(revisions, revision)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	commitStarted := time.Now()
	err := s.apply(&batch)
	duration := time.Since(commitStarted)
	outcome := tarp.Committed
	if err != nil {
		outcome = tarp.NotApplied
		// An unhealthy handle may wrap an earlier uncertain operation.
		// Tarp reports this batch's own outcome as a top-level OpError.
		if operationError, ok := err.(*tarp.OpError); ok {
			outcome = operationError.Outcome
		}
	}
	if outcome == tarp.Unknown || errors.Is(err, tarp.ErrUnhealthy) {
		s.fenced.Store(true)
	}
	if s.observer != nil {
		s.observer.ObserveCommit(duration, outcome)
	}
	switch outcome {
	case tarp.Committed:
		return revisions, nil
	case tarp.Unknown:
		return nil, document.ErrUnknownCommit
	default:
		return nil, s.storageError(err)
	}
}

func collectionPrefix(collection string) []byte {
	return append([]byte{documentPrefix, byte(len(collection))}, collection...)
}

func storageKey(key document.Key) []byte {
	return append(collectionPrefix(key.Collection), key.ID...)
}

func encode(revision document.Revision, body []byte) []byte {
	record := make([]byte, recordHeader+len(body))
	record[0] = recordVersion
	copy(record[1:recordHeader], revision[:])
	copy(record[recordHeader:], body)
	return record
}

func decode(key document.Key, record []byte) (document.Document, error) {
	if len(record) <= recordHeader || len(record) > recordHeader+document.MaxBodyBytes || record[0] != recordVersion {
		return document.Document{}, errors.New("invalid stored document record")
	}
	return document.Document{
		Key:      key,
		Revision: document.Revision(record[1:recordHeader]),
		Body:     record[recordHeader:],
	}, nil
}

func (s *Store) storageError(err error) error {
	switch {
	case errors.Is(err, tarp.ErrUnhealthy):
		s.fenced.Store(true)
		return document.ErrUnavailable
	case errors.Is(err, tarp.ErrNotFound):
		return document.ErrNotFound
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	default:
		return fmt.Errorf("%w: %w", document.ErrUnavailable, err)
	}
}
