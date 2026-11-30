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
	ObserveStorageWriteError(error)
}

type Store struct {
	db       *tarp.DB
	dir      string
	apply    func(*tarp.WriteBatch) error
	observer ApplyObserver

	indexMu          sync.RWMutex
	indexes          indexCatalog
	indexDefinitions []document.IndexDefinition
	indexJob         sync.Mutex
	pendingIndex     *indexBuild // Protected by mutation.
	mutation         chan struct{}
	fenced           atomic.Bool
	fenceSignal      chan struct{}
}

func (o Options) OpenExistingWithObserver(ctx context.Context, dir string, observer ApplyObserver) (*Store, error) {
	db, err := tarp.OpenExisting(ctx, dir, o.tarpOptions())
	if err != nil {
		return nil, err
	}
	return newStore(ctx, db, dir, observer)
}

func newStore(ctx context.Context, db *tarp.DB, dir string, observer ApplyObserver) (*Store, error) {
	indexes, err := readIndexCatalog(ctx, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{
		db:               db,
		dir:              dir,
		apply:            db.Apply,
		observer:         observer,
		indexes:          indexes,
		indexDefinitions: indexes.definitions(),
		mutation:         make(chan struct{}, 1),
		fenceSignal:      make(chan struct{}),
	}, nil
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

func (s *Store) FenceSignal() <-chan struct{} {
	return s.fenceSignal
}

func (s *Store) fence() {
	if s.fenced.CompareAndSwap(false, true) {
		close(s.fenceSignal)
	}
}

func (s *Store) Get(ctx context.Context, key document.Key) (document.Document, error) {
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
		snapshot, err := s.readSnapshot(ctx)
		if err != nil {
			yield(document.Document{}, err)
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

func (s *Store) readSnapshot(ctx context.Context) (*tarp.Snapshot, error) {
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, err := s.db.Snapshot()
	if err != nil {
		return nil, s.storageError(err)
	}
	return snapshot, nil
}

func (s *Store) Apply(ctx context.Context, operations []document.Operation) ([]document.Revision, error) {
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}
	waitStarted := time.Now()
	waitErr := s.acquireMutation(ctx)
	if s.observer != nil {
		s.observer.ObserveApplyWait(time.Since(waitStarted))
	}
	if waitErr != nil {
		return nil, waitErr
	}
	defer s.releaseMutation()

	var batch tarp.WriteBatch
	var pendingErr error
	revisions := make([]document.Revision, 0, len(operations))
	for _, op := range operations {
		current, err := s.lookup(ctx, op.Key)
		if err != nil && !errors.Is(err, document.ErrNotFound) {
			return nil, err
		}
		if err := op.Check(current.Revision, err == nil); err != nil {
			return nil, err
		}
		if op.Kind == document.CheckRevision {
			continue
		}
		newBody := op.Body
		if op.Kind == document.Delete {
			newBody = nil
		}
		if err := s.addIndexChanges(ctx, &batch, op.Key, current.Body, newBody, &pendingErr); err != nil {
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
	if batch.Len() == 0 {
		return revisions, nil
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
		s.fence()
	}
	if s.observer != nil {
		s.observer.ObserveCommit(duration, outcome)
		if err != nil {
			s.observer.ObserveStorageWriteError(err)
		}
	}
	switch outcome {
	case tarp.Committed:
		if pendingErr != nil {
			s.pendingIndex.err = pendingErr
		}
		return revisions, nil
	case tarp.Unknown:
		return nil, document.ErrUnknownCommit
	default:
		return nil, s.storageError(err)
	}
}

func (s *Store) acquireMutation(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.FenceSignal():
		return document.ErrUnavailable
	case s.mutation <- struct{}{}:
	}
	if err := ctx.Err(); err != nil {
		s.releaseMutation()
		return err
	}
	if s.Fenced() {
		s.releaseMutation()
		return document.ErrUnavailable
	}
	return nil
}

func (s *Store) releaseMutation() {
	<-s.mutation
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
		s.fence()
		return document.ErrUnavailable
	case errors.Is(err, tarp.ErrNotFound):
		return document.ErrNotFound
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	default:
		return fmt.Errorf("%w: %w", document.ErrUnavailable, err)
	}
}
