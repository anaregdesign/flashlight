package tarpstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
	"google.golang.org/protobuf/proto"
)

const (
	documentPrefix         = 1
	encodedTimeSize        = 8
	maxDocumentRecordBytes = document.MaxBodyBytes + document.MaxCollectionBytes + document.MaxIDBytes + 64
	initialUpdateTime      = document.MinUpdateTime - 1
)

var updateTimeKey = []byte{0, 1}

type Store struct {
	db        *tarp.DB
	documents tarp.View[[]byte, *document.Document]
	dir       string
	apply     func(*tarp.WriteBatch) error
	observer  Observer
	now       func() time.Time

	lastUpdateTime document.UpdateTime // Protected by mutation.

	indexMu          sync.RWMutex
	indexes          indexCatalog
	indexDefinitions []document.IndexDefinition
	indexJob         sync.Mutex
	pendingIndex     *indexBuild // Protected by mutation.
	mutation         chan struct{}
	fenced           atomic.Bool
	fenceSignal      chan struct{}
}

func (o Options) OpenExistingWithObserver(ctx context.Context, dir string, observer Observer) (*Store, error) {
	db, err := tarp.OpenExisting(ctx, dir, o.tarpOptions())
	if err != nil {
		return nil, err
	}
	return newStore(ctx, db, dir, observer)
}

func newStore(ctx context.Context, db *tarp.DB, dir string, observer Observer) (*Store, error) {
	documents, err := tarp.Bind[[]byte, *document.Document](db, tarp.BytesCodec{}, documentCodec{})
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	lastUpdateTime, err := readLastUpdateTime(ctx, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	indexes, err := readIndexCatalog(ctx, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{
		db:               db,
		documents:        documents,
		dir:              dir,
		apply:            db.Apply,
		observer:         observer,
		now:              time.Now,
		lastUpdateTime:   lastUpdateTime,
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

func (s *Store) Get(ctx context.Context, key document.Key) (*document.Document, error) {
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}
	defer s.observePhase("Get", "read", s.observationStart())
	return s.readDocument(ctx, key, storageKey(key))
}

func (s *Store) BatchGet(ctx context.Context, keys []document.Key) iter.Seq2[document.LookupResult, error] {
	return func(yield func(document.LookupResult, error) bool) {
		started := s.observationStart()
		snapshot, err := s.readSnapshot(ctx)
		s.observePhase("BatchGet", "snapshot", started)
		if err != nil {
			yield(document.LookupResult{}, err)
			return
		}
		defer snapshot.Close()

		var rows int
		yield, finish := observeReadIterator(s, "BatchGet", "read", yield, &rows)
		defer finish()
		for _, key := range keys {
			result := document.LookupResult{Key: key}
			doc, err := snapshot.GetContext(ctx, storageKey(key))
			rows++
			switch {
			case errors.Is(err, tarp.ErrNotFound):
			case err != nil:
				yield(document.LookupResult{}, s.storageError(err))
				return
			default:
				if err := validateDocumentIdentity(key, doc); err != nil {
					yield(document.LookupResult{}, err)
					return
				}
				result.Document = doc
				result.Found = true
			}
			if !yield(result, nil) {
				return
			}
		}
	}
}

func (s *Store) readDocument(ctx context.Context, key document.Key, encodedKey []byte) (*document.Document, error) {
	doc, err := s.documents.GetContext(ctx, encodedKey)
	if err != nil {
		return nil, s.storageError(err)
	}
	if err := validateDocumentIdentity(key, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *Store) Scan(ctx context.Context, collection, afterID string) iter.Seq2[*document.Document, error] {
	return func(yield func(*document.Document, error) bool) {
		started := s.observationStart()
		snapshot, err := s.readSnapshot(ctx)
		s.observePhase("List", "snapshot", started)
		if err != nil {
			yield(nil, err)
			return
		}
		defer snapshot.Close()

		var rows int
		yield, finish := observeReadIterator(s, "List", "scan", yield, &rows)
		defer finish()
		prefix := collectionPrefix(collection)
		lower, upper := prefix, slices.Clone(prefix)
		upper[len(upper)-1]++
		if afterID != "" {
			// A zero byte sorts after the exact key and before every valid suffix.
			lower = append(append(lower, afterID...), 0)
		}

		for entry, err := range snapshot.ScanRange(ctx, lower, upper) {
			if err != nil {
				yield(nil, s.storageError(err))
				return
			}
			rows++
			key := document.Key{Collection: collection, ID: string(entry.Key[len(prefix):])}
			if err := validateDocumentIdentity(key, entry.Value); err != nil {
				yield(nil, err)
				return
			}
			if !yield(entry.Value, nil) {
				return
			}
		}
	}
}

func (s *Store) readSnapshot(ctx context.Context) (*tarp.TypedSnapshot[[]byte, *document.Document], error) {
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, err := s.documents.Snapshot()
	if err != nil {
		return nil, s.storageError(err)
	}
	return snapshot, nil
}

func (s *Store) Apply(ctx context.Context, operations []document.Operation) (*document.UpdateTime, error) {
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
	prepareStarted := s.observationStart()
	var prepareDuration time.Duration
	var documentRecords, batchRecords, metadataRecords int
	defer func() {
		if !prepareStarted.IsZero() {
			prepareDuration = time.Since(prepareStarted)
		}
		s.releaseMutation()
		if s.observer != nil {
			s.observer.ObserveStoragePhase("Apply", "prepare", prepareDuration)
			if batchRecords > 0 {
				s.observer.ObserveApplyRecords(documentRecords, batchRecords-documentRecords-metadataRecords, metadataRecords)
			}
		}
	}()

	// The document values, indexes, and timestamp high-water use different
	// encodings but must publish in one Tarp commit.
	var batch tarp.WriteBatch
	var pendingErr error
	var batchUpdateTime *document.UpdateTime
	for _, op := range operations {
		key := storageKey(op.Key)
		current, err := s.readDocument(ctx, op.Key, key)
		exists := err == nil
		if err != nil && !errors.Is(err, document.ErrNotFound) {
			return nil, err
		}
		var createTime, currentUpdateTime document.UpdateTime
		if exists {
			createTime = document.UpdateTime(current.GetCreateTime().AsTime().UnixMicro())
			currentUpdateTime = document.UpdateTime(current.GetUpdateTime().AsTime().UnixMicro())
		}
		if err := op.Check(currentUpdateTime, exists); err != nil {
			return nil, err
		}
		if op.Kind == document.Check || op.Kind == document.Delete && !exists {
			continue
		}
		var previous *flashlightv1.MapValue
		if exists {
			previous = &flashlightv1.MapValue{Fields: current.GetFields()}
		}
		newBody := op.Body
		if op.Kind == document.Delete {
			newBody = nil
		} else if op.UpdateMask != nil {
			newBody, err = mergeDocumentBody(op, previous)
			if err != nil {
				return nil, err
			}
		}
		if err := s.addIndexChanges(ctx, &batch, op.Key, previous, newBody, &pendingErr); err != nil {
			return nil, err
		}

		documentRecords++
		if op.Kind == document.Delete {
			batch.Delete(key)
			continue
		}
		if batchUpdateTime == nil {
			updateTime, err := s.nextUpdateTime()
			if err != nil {
				return nil, err
			}
			batchUpdateTime = &updateTime
		}
		if !exists {
			createTime = *batchUpdateTime
		}
		record, err := encode(op.Key, createTime, *batchUpdateTime, newBody)
		if err != nil {
			return nil, err
		}
		batch.Put(key, record)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if batch.Len() == 0 {
		return batchUpdateTime, nil
	}
	if batchUpdateTime != nil {
		batch.Put(updateTimeKey, encodeUpdateTime(*batchUpdateTime))
		metadataRecords = 1
	}

	if s.observer != nil {
		batchRecords = batch.Len()
		prepareDuration = time.Since(prepareStarted)
		prepareStarted = time.Time{}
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
		if batchUpdateTime != nil {
			s.lastUpdateTime = *batchUpdateTime
		}
		if pendingErr != nil {
			s.pendingIndex.err = pendingErr
		}
		return batchUpdateTime, nil
	case tarp.Unknown:
		return nil, document.ErrUnknownCommit
	default:
		return nil, s.storageError(err)
	}
}

func mergeDocumentBody(op document.Operation, previous *flashlightv1.MapValue) (*flashlightv1.MapValue, error) {
	merged, err := op.UpdateMask.Merge(previous, op.Body)
	if err != nil {
		return nil, err
	}
	if err := document.ValidateBody(merged); err != nil {
		return nil, fmt.Errorf("invalid merged document body: %w", err)
	}
	return merged, nil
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

func (s *Store) nextUpdateTime() (document.UpdateTime, error) {
	now := s.now().UTC()
	if now.Year() < 1 || now.Year() > 9999 {
		return 0, fmt.Errorf("clock is outside the supported timestamp range: %w", document.ErrUnavailable)
	}
	if s.lastUpdateTime == document.MaxUpdateTime {
		return 0, fmt.Errorf("database update time exhausted: %w", document.ErrResourceLimit)
	}
	return max(document.UpdateTime(now.UnixMicro()), s.lastUpdateTime+1), nil
}

func encodeUpdateTime(updateTime document.UpdateTime) []byte {
	return binary.BigEndian.AppendUint64(nil, uint64(updateTime))
}

func readLastUpdateTime(ctx context.Context, db *tarp.DB) (document.UpdateTime, error) {
	raw, err := db.GetContext(ctx, updateTimeKey)
	if errors.Is(err, tarp.ErrNotFound) {
		// The first Put persists the clock with the document in one batch.
		return initialUpdateTime, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read database update time: %w", err)
	}
	if len(raw) != encodedTimeSize {
		return 0, errors.New("invalid stored database update time")
	}
	value := document.UpdateTime(binary.BigEndian.Uint64(raw))
	if !value.Valid() {
		return 0, errors.New("invalid stored database update time")
	}
	return value, nil
}

func encode(key document.Key, createTime, updateTime document.UpdateTime, body *flashlightv1.MapValue) ([]byte, error) {
	return (documentCodec{}).Encode(&document.Document{
		Key:        &flashlightv1.DocumentKey{Collection: key.Collection, Id: key.ID},
		Fields:     body.GetFields(),
		CreateTime: createTime.Proto(),
		UpdateTime: updateTime.Proto(),
	})
}

var errInvalidDocumentRecord = errors.New("invalid stored document")

type documentCodec struct{}

func (documentCodec) Encode(doc *document.Document) ([]byte, error) {
	if err := validateDocumentValue(doc); err != nil {
		return nil, err
	}
	return proto.Marshal(doc)
}

func (documentCodec) Decode(data []byte) (*document.Document, error) {
	if len(data) == 0 || len(data) > maxDocumentRecordBytes {
		return nil, errInvalidDocumentRecord
	}
	doc := &document.Document{}
	// Each nested map adds an outer message, a map entry, and the Value.
	options := proto.UnmarshalOptions{RecursionLimit: 3*document.MaxValueDepth + 4}
	if err := options.Unmarshal(data, doc); err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidDocumentRecord, err)
	}
	if err := validateDocumentValue(doc); err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidDocumentRecord, err)
	}
	return doc, nil
}

func validateDocumentValue(doc *document.Document) error {
	if !document.KeyFromProto(doc.GetKey()).Valid() {
		return document.ErrInvalidArgument
	}
	createTime, createErr := document.ParseUpdateTime(doc.GetCreateTime())
	updateTime, updateErr := document.ParseUpdateTime(doc.GetUpdateTime())
	if createErr != nil || updateErr != nil || createTime > updateTime {
		return document.ErrInvalidArgument
	}
	return document.ValidateBody(&flashlightv1.MapValue{Fields: doc.GetFields()})
}

func validateDocumentIdentity(key document.Key, doc *document.Document) error {
	if document.KeyFromProto(doc.GetKey()) != key {
		return errInvalidDocumentRecord
	}
	return nil
}

func (s *Store) storageError(err error) error {
	switch {
	case errors.Is(err, tarp.ErrUnhealthy):
		s.fence()
		return document.ErrUnavailable
	case errors.Is(err, errInvalidDocumentRecord):
		return err
	case errors.Is(err, tarp.ErrNotFound):
		return document.ErrNotFound
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, tarp.ErrTooLarge):
		return fmt.Errorf("%w: %w", document.ErrResourceLimit, err)
	default:
		return fmt.Errorf("%w: %w", document.ErrUnavailable, err)
	}
}
