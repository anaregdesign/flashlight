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
	applyQueue       applyQueue
	mutation         chan struct{}
	fenced           atomic.Bool
	fenceSignal      chan struct{}
}

func (o Options) OpenExistingWithObserver(ctx context.Context, dir string, observer Observer) (*Store, error) {
	options := o.tarpOptions()
	options.CommitTelemetry = observer != nil
	db, err := tarp.OpenExisting(ctx, dir, options)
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

func (s *Store) CommitStats() tarp.CommitStats {
	return s.db.CommitStats()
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

func (s *Store) List(ctx context.Context, collection, afterID string, page *document.Page) (bool, error) {
	started := s.observationStart()
	snapshot, err := s.readSnapshot(ctx)
	s.observePhase("List", "snapshot", started)
	if err != nil {
		return false, err
	}
	defer snapshot.Close()

	var rows int
	var pageTime time.Duration
	if s.observer != nil {
		started := time.Now()
		defer func() {
			s.observer.ObserveStoragePhase("List", "scan", time.Since(started)-pageTime)
			s.observer.ObserveStorageReadWork("List", rows)
		}()
	}
	prefix := collectionPrefix(collection)
	lower, upper := prefix, slices.Clone(prefix)
	upper[len(upper)-1]++
	if afterID != "" {
		// A zero byte sorts after the exact key and before every valid suffix.
		lower = append(append(lower, afterID...), 0)
	}
	for entry, err := range snapshot.ScanRange(ctx, lower, upper) {
		if err != nil {
			return false, s.storageError(err)
		}
		rows++
		key := document.Key{Collection: collection, ID: string(entry.Key[len(prefix):])}
		if err := validateDocumentIdentity(key, entry.Value); err != nil {
			return false, err
		}
		pageStarted := s.observationStart()
		added, err := page.Add(entry.Value)
		if !pageStarted.IsZero() {
			pageTime += time.Since(pageStarted)
		}
		if err != nil {
			return false, err
		}
		if !added {
			return true, nil
		}
		if page.Full() {
			lower = append(entry.Key[:len(entry.Key):len(entry.Key)], 0)
			break
		}
	}
	if page.Full() {
		// The count limit is known. Only the successor key is needed to decide
		// whether to return a token. The value can be decoded on its own page.
		for _, err := range snapshot.KeysRange(ctx, lower, upper) {
			if err != nil {
				return false, s.storageError(err)
			}
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) readSnapshot(ctx context.Context) (*tarp.TypedSnapshot[[]byte, *document.Document], error) {
	return s.readSnapshotFrom(ctx, s.documents)
}

func (s *Store) readSnapshotFrom(ctx context.Context, documents tarp.View[[]byte, *document.Document]) (*tarp.TypedSnapshot[[]byte, *document.Document], error) {
	if s.Fenced() {
		return nil, document.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, err := documents.Snapshot()
	if err != nil {
		return nil, s.storageError(err)
	}
	return snapshot, nil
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

func (s *Store) nextUpdateTime(last document.UpdateTime) (document.UpdateTime, error) {
	now := s.now().UTC()
	if now.Year() < 1 || now.Year() > 9999 {
		return 0, fmt.Errorf("clock is outside the supported timestamp range: %w", document.ErrUnavailable)
	}
	if last == document.MaxUpdateTime {
		return 0, fmt.Errorf("database update time exhausted: %w", document.ErrResourceLimit)
	}
	return max(document.UpdateTime(now.UnixMicro()), last+1), nil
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

type documentDecodeWork struct {
	bytes              int
	decode, validation time.Duration
}

func (documentCodec) Encode(doc *document.Document) ([]byte, error) {
	if err := validateDocumentValue(doc); err != nil {
		return nil, err
	}
	return proto.Marshal(doc)
}

func (c documentCodec) Decode(data []byte) (*document.Document, error) {
	return c.decode(data, nil)
}

func (documentCodec) decode(data []byte, work *documentDecodeWork) (*document.Document, error) {
	var started time.Time
	if work != nil {
		started = time.Now()
		work.bytes += len(data)
	}
	if len(data) == 0 || len(data) > maxDocumentRecordBytes {
		if work != nil {
			work.decode += time.Since(started)
		}
		return nil, errInvalidDocumentRecord
	}
	doc := &document.Document{}
	// Each nested map adds an outer message, a map entry, and the Value.
	options := proto.UnmarshalOptions{RecursionLimit: 3*document.MaxValueDepth + 4}
	err := options.Unmarshal(data, doc)
	if work != nil {
		now := time.Now()
		work.decode += now.Sub(started)
		started = now
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidDocumentRecord, err)
	}
	err = validateDocumentValue(doc)
	if work != nil {
		work.validation += time.Since(started)
	}
	if err != nil {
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
