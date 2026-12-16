// Package hitchstore persists Flashlight documents in a dedicated Hitch Keyspace.
package hitchstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	kv "github.com/anaregdesign/hitch/pb/hitch/kv/v1"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
)

const (
	manifestVersion = 3
	maxHitchEntries = 128
	maxHitchMessage = 4 << 20
	maxHitchKey     = 16 << 10
	maxHitchValue   = 512 << 10
)

var (
	catalogKey       = []byte{0, 0}
	ErrUninitialized = errors.New("Flashlight keyspace is not initialized")
	ErrNotEmpty      = errors.New("Flashlight initialization requires an empty Hitch keyspace")
)

// Keyspace is the subset of the public Hitch SDK used by Flashlight.
type Keyspace interface {
	Name() string
	Get(context.Context, *kv.GetRequest) (*kv.GetResponse, error)
	BatchGetKeys(context.Context, [][]byte) ([]*kv.BatchGetResult, error)
	Scan(context.Context, *kv.ScanRequest) (*kv.ScanResponse, error)
	Apply(context.Context, *kv.ApplyRequest) (*kv.ApplyResponse, error)
}

var _ Keyspace = (*hitch.Keyspace)(nil)
var _ document.Store = (*Store)(nil)

type Observer interface {
	ObserveHitchCommit(time.Duration, string)
	ObserveHitchReady(string, bool)
	ObserveQueryWork(entries, documents, bytes int)
}

type Store struct {
	space           Keyspace
	catalog         []byte
	indexes         indexCatalog
	feed            *document.ChangeFeed
	messages        messaging
	projectionSlots chan struct{}
	now             func() time.Time
	claims          keyClaims
	unready         atomic.Bool
	observer        Observer
}

type manifest struct {
	Feed    *document.ChangeFeed       `json:"feed,omitempty"`
	Version int                        `json:"version"`
	Indexes []document.IndexDefinition `json:"indexes"`
}

func Initialize(ctx context.Context, space Keyspace, definitions []document.IndexDefinition, feed *document.ChangeFeed) error {
	if err := feed.Validate(definitions); err != nil {
		return err
	}
	if _, err := buildCatalog(definitions); err != nil {
		return err
	}
	data, err := json.Marshal(manifest{Feed: feed, Version: manifestVersion, Indexes: definitions})
	if err != nil {
		return err
	}
	request := &kv.ApplyRequest{Keyspace: space.Name(), Checks: []*kv.Check{checkedRecord(catalogKey, nil)},
		Mutations: []*kv.Mutation{hitch.PutMutation(catalogKey, data)}}
	if err := validateBatch(request); err != nil {
		return err
	}
	// Scan through empty shard pages. A dedicated Keyspace must not contain
	// records from another application, even at keys Flashlight doesn't use.
	scan := &kv.ScanRequest{Limit: 1}
	for {
		page, err := space.Scan(ctx, scan)
		if err != nil {
			return storageError(err)
		}
		if len(page.GetRecords()) != 0 {
			return ErrNotEmpty
		}
		token := page.GetNextPageToken()
		if len(token) == 0 {
			break
		}
		if bytes.Equal(scan.PageToken, token) {
			return errors.New("Hitch initialization scan did not advance")
		}
		scan.PageToken = token
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := space.Apply(ctx, request)
	switch {
	case err != nil:
		return storageError(err)
	case result.GetConditionFailed() != nil:
		return ErrNotEmpty
	case result.GetApplied() == nil:
		return document.ErrUnknownCommit
	default:
		return nil
	}
}

func Open(ctx context.Context, space Keyspace, observer Observer) (*Store, error) {
	response, err := space.Get(ctx, &kv.GetRequest{Key: catalogKey})
	if err != nil {
		return nil, storageError(err)
	}
	record := response.GetRecord()
	if record == nil {
		return nil, ErrUninitialized
	}
	var m manifest
	if !bytes.Equal(record.GetKey(), catalogKey) || json.Unmarshal(record.GetValue(), &m) != nil || m.Version != manifestVersion {
		return nil, errors.New("invalid or unsupported Flashlight keyspace manifest")
	}
	if err := m.Feed.Validate(m.Indexes); err != nil {
		return nil, err
	}
	catalog, err := buildCatalog(m.Indexes)
	if err != nil {
		return nil, fmt.Errorf("invalid stored index catalog: %w", err)
	}
	s := &Store{projectionSlots: make(chan struct{}, projectionConcurrency), feed: m.Feed, space: space, catalog: record.GetValue(), indexes: catalog, now: time.Now,
		claims: keyClaims{owners: make(map[document.Key]chan struct{})}, observer: observer}
	if keyspace, ok := space.(*hitch.Keyspace); ok && m.Feed != nil {
		s.messages = hitchMessages{keyspace}
	}
	if observer != nil {
		observer.ObserveHitchReady(space.Name(), true)
	}
	return s, nil
}

func (s *Store) Unready() bool { return s.unready.Load() }

// WatchHealth samples the actual Keyspace, not just Catalog routing.
func (s *Store) WatchHealth(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			probe, stop := context.WithTimeout(ctx, 2*time.Second)
			response, err := s.space.Get(probe, &kv.GetRequest{Key: catalogKey})
			stop()
			if ctx.Err() != nil {
				return
			}
			if err == nil && !bytes.Equal(response.GetRecord().GetValue(), s.catalog) {
				err = errors.New("Flashlight keyspace manifest changed or disappeared")
			}
			bad := err != nil
			if s.unready.Swap(bad) != bad {
				if s.observer != nil {
					s.observer.ObserveHitchReady(s.space.Name(), !bad)
				}
				if bad {
					slog.Warn("Hitch keyspace is unavailable", "error", err)
				} else {
					slog.Info("Hitch keyspace is ready")
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *Store) Get(ctx context.Context, key document.Key) (*document.Document, error) {
	encoded := storageKey(key)
	response, err := s.space.Get(ctx, &kv.GetRequest{Key: encoded})
	if err != nil {
		return nil, storageError(err)
	}
	row, err := decodeRow(response.GetRecord(), key, encoded)
	if err != nil {
		return nil, err
	}
	if row.live == nil {
		return nil, document.ErrNotFound
	}
	return row.live, nil
}

func (s *Store) BatchGet(ctx context.Context, keys []document.Key) iter.Seq2[document.LookupResult, error] {
	return func(yield func(document.LookupResult, error) bool) {
		if len(keys) == 0 {
			return
		}
		encoded := make([][]byte, len(keys))
		for i, key := range keys {
			encoded[i] = storageKey(key)
		}
		results, err := s.space.BatchGetKeys(ctx, encoded)
		if err != nil {
			yield(document.LookupResult{}, storageError(err))
			return
		}
		if len(results) != len(keys) {
			yield(document.LookupResult{}, errors.New("incomplete Hitch BatchGet response"))
			return
		}
		for i, result := range results {
			row, err := decodeRow(result.GetRecord(), keys[i], encoded[i])
			if err != nil {
				yield(document.LookupResult{}, err)
				return
			}
			slot := document.LookupResult{Key: keys[i], Document: row.live, Found: row.live != nil}
			if !yield(slot, nil) {
				return
			}
		}
	}
}

func storageError(err error) error {
	switch {
	case errors.Is(err, hitch.ErrUnknownCommit):
		return errors.Join(document.ErrUnknownCommit, err)
	case errors.Is(err, hitch.ErrTransactionConflict):
		return errors.Join(document.ErrConflict, err)
	case errors.Is(err, hitch.ErrInvalidCursor):
		return errors.Join(document.ErrInvalidArgument, err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case connect.CodeOf(err) == connect.CodeResourceExhausted:
		return errors.Join(document.ErrResourceLimit, err)
	case connect.CodeOf(err) == connect.CodeDeadlineExceeded:
		return errors.Join(context.DeadlineExceeded, err)
	case connect.CodeOf(err) == connect.CodeCanceled:
		return errors.Join(context.Canceled, err)
	default:
		return errors.Join(document.ErrUnavailable, err)
	}
}

func validateBatch(request *kv.ApplyRequest) error {
	if len(request.Checks)+len(request.Mutations) > maxHitchEntries || proto.Size(request) > maxHitchMessage {
		return fmt.Errorf("Apply exceeds the Hitch transaction budget: %w", document.ErrResourceLimit)
	}
	for _, check := range request.Checks {
		if len(check.GetKey()) > maxHitchKey {
			return document.ErrResourceLimit
		}
	}
	for _, mutation := range request.Mutations {
		if len(mutation.GetKey()) > maxHitchKey || len(mutation.GetPutValue()) > maxHitchValue {
			return document.ErrResourceLimit
		}
	}
	return nil
}
