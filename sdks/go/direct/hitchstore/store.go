// Package hitchstore persists Flashlight documents in a dedicated Hitch Keyspace.
package hitchstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	sdk "github.com/anaregdesign/flashlight/sdks/go"
	"iter"
	"strings"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/proto"
)

const (
	manifestVersion    = 5
	ttlManifestVersion = 6
	maxHitchEntries    = 128
	maxHitchMessage    = 4 << 20
	maxHitchKey        = 16 << 10
	maxHitchValue      = 512 << 10
)

var (
	catalogKey       = []byte{0, 0}
	ErrUninitialized = errors.New("Flashlight keyspace is not initialized")
	ErrNotEmpty      = errors.New("Flashlight initialization requires an empty Hitch keyspace")
)

// Keyspace is the subset of the public Hitch SDK used by Flashlight.
type Keyspace interface {
	Name() string
	Get(context.Context, *hitch.GetRequest) (*hitch.GetResponse, error)
	BatchGetKeys(context.Context, [][]byte) ([]*hitch.BatchGetResult, error)
	Scan(context.Context, *hitch.ScanRequest) (*hitch.ScanResponse, error)
	Apply(context.Context, *hitch.ApplyRequest) (*hitch.ApplyResponse, error)
}

var _ Keyspace = (*hitch.Keyspace)(nil)
var _ document.Store = (*Store)(nil)

type Observer interface {
	ObserveHitchCommit(time.Duration, string)
	ObserveHitchReady(string, bool)
	ObserveQueryWork(entries, documents, bytes int)
}

type Store struct {
	space     Keyspace
	history   string
	ttl       []string
	catalog   []byte
	indexes   indexCatalog
	feed      *document.ChangeFeed
	messages  messaging
	gate      *governor.Gate
	telemetry *operations.Metrics
	now       func() time.Time
	claims    keyClaims
	observer  Observer
}

type manifest struct {
	TTL     []string                   `json:"ttl,omitempty"`
	History string                     `json:"history"`
	Feed    *document.ChangeFeed       `json:"feed,omitempty"`
	Version int                        `json:"version"`
	Indexes []document.IndexDefinition `json:"indexes"`
}

// NamespaceName accepts only a canonical borrowed Flashlight Keyspace.
func NamespaceName(space Keyspace) (string, error) {
	if ks, ok := space.(*hitch.Keyspace); space == nil || ok && ks == nil {
		return "", document.ErrInvalidArgument
	}
	key := space.Name()
	name := strings.TrimPrefix(key, "flashlight.")
	expected, err := sdk.NamespaceKeyspace(name)
	if err != nil || key != expected {
		return "", document.ErrInvalidArgument
	}
	return name, nil
}

// Initialize provisions one immutable policy. Only the optional named
// collections permit selection for Document TTL on full Put.
func Initialize(ctx context.Context, space Keyspace, definitions []document.IndexDefinition, feed *document.ChangeFeed, ttl ...string) error {
	version, err := policyVersion(ttl)
	if err != nil {
		return err
	}
	if _, err := NamespaceName(space); err != nil {
		return err
	}
	if err := feed.Validate(definitions); err != nil {
		return err
	}
	if _, err := buildCatalog(definitions); err != nil {
		return err
	}
	if feed != nil {
		value := *feed
		value.RoutingRevision = feed.Revision()
		feed = &value
		if h, ok := space.(*hitch.Keyspace); ok {
			if _, err := layout(ctx, h, feed); err != nil {
				return err
			}
		}
	}
	data, err := json.Marshal(manifest{History: rand.Text(), Feed: feed, Version: version, TTL: ttl, Indexes: definitions})
	if err != nil {
		return err
	}
	request := &hitch.ApplyRequest{Keyspace: space.Name(), Checks: []*hitch.Check{checkedRecord(catalogKey, nil)},
		Mutations: []*hitch.Mutation{hitch.PutMutation(catalogKey, data)}}
	if err := validateBatch(request); err != nil {
		return err
	}
	// Scan through empty shard pages. A dedicated Keyspace must not contain
	// records from another application, even at keys Flashlight doesn't use.
	scan := &hitch.ScanRequest{Limit: 1}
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
	if err := submit(ctx, space, request); err != nil {
		if err == errCheckFailed {
			return ErrNotEmpty
		}
		return storageError(err)
	}
	return nil
}

func Open(ctx context.Context, space Keyspace, observer Observer) (*Store, error) {
	if _, err := NamespaceName(space); err != nil {
		return nil, err
	}
	response, err := space.Get(ctx, &hitch.GetRequest{Key: catalogKey})
	if err != nil {
		return nil, storageError(err)
	}
	record := response.GetRecord()
	if record == nil {
		return nil, ErrUninitialized
	}
	var m manifest
	if !bytes.Equal(record.GetKey(), catalogKey) || json.Unmarshal(record.GetValue(), &m) != nil || m.Feed != nil && m.Feed.RoutingRevision == 0 || len(m.History) != 26 || bytes.ContainsAny([]byte(m.History), ":/") {
		return nil, errors.New("invalid or unsupported Flashlight keyspace manifest")
	}
	if version, err := policyVersion(m.TTL); err != nil || m.Version != version {
		return nil, errors.New("invalid or unsupported Flashlight keyspace manifest")
	}
	if err := m.Feed.Validate(m.Indexes); err != nil {
		return nil, err
	}
	catalog, err := buildCatalog(m.Indexes)
	if err != nil {
		return nil, fmt.Errorf("invalid stored index catalog: %w", err)
	}
	gate, err := governor.New(ctx, governor.DefaultConfig())
	if err != nil {
		return nil, err
	}
	s := &Store{history: m.History, ttl: m.TTL, gate: gate, feed: m.Feed, space: space, catalog: record.GetValue(), indexes: catalog, now: time.Now,
		claims: keyClaims{owners: make(map[document.Key]chan struct{})}, observer: observer}
	if keyspace, ok := space.(*hitch.Keyspace); ok && m.Feed != nil {
		if _, err := layout(ctx, keyspace, m.Feed); err != nil {
			return nil, err
		}
		s.messages = hitchMessages{keyspace}
	}
	if observer != nil {
		observer.ObserveHitchReady(space.Name(), true)
	}
	return s, nil
}

func (s *Store) Get(ctx context.Context, key document.Key) (*document.Document, error) {
	encoded := storageKey(key)
	response, err := s.space.Get(ctx, &hitch.GetRequest{Key: encoded})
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
	case errors.Is(err, hitch.ErrResourceExhausted):
		return errors.Join(document.ErrResourceLimit, err)
	default:
		return errors.Join(document.ErrUnavailable, err)
	}
}

func validateBatch(request *hitch.ApplyRequest) error {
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

// ListScope binds List continuations to the exact provisioned history.
// Replicas derive the same value from the persisted manifest.
func (s *Store) ListScope() string { return s.space.Name() + "/" + s.history }
