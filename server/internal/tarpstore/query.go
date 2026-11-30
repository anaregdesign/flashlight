package tarpstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

const queryTokenVersion byte = 1

type queryBounds struct {
	lower []byte
	upper []byte
}

func (idx readyIndex) bounds(prefix []byte, request document.Query) (queryBounds, error) {
	fields := idx.definition.Fields
	n := len(request.EqualPrefix)
	if n > len(fields) || (request.NextRange != nil && n == len(fields)) {
		return queryBounds{}, document.ErrInvalidArgument
	}
	base := bytes.Clone(prefix)
	for i, value := range request.EqualPrefix {
		var err error
		base, err = appendIndexScalar(base, fields[i].Type, value)
		if err != nil {
			return queryBounds{}, err
		}
	}
	lower, upper := tarp.PrefixRange(base)
	if interval := request.NextRange; interval != nil {
		field := fields[n].Type
		var err error
		if interval.Lower != nil {
			lower, err = appendIndexScalar(bytes.Clone(base), field, *interval.Lower)
			if err != nil {
				return queryBounds{}, err
			}
		}
		if interval.Upper != nil {
			upper, err = appendIndexScalar(bytes.Clone(base), field, *interval.Upper)
			if err != nil {
				return queryBounds{}, err
			}
		}
		if bytes.Compare(lower, upper) >= 0 {
			return queryBounds{}, fmt.Errorf("range lower bound must precede the upper bound: %w", document.ErrInvalidArgument)
		}
	}
	return queryBounds{lower: lower, upper: upper}, nil
}

func (b queryBounds) fingerprint() [sha256.Size]byte {
	data := make([]byte, 0, 4+len(b.lower)+len(b.upper))
	data = binary.BigEndian.AppendUint32(data, uint32(len(b.lower)))
	data = append(data, b.lower...)
	data = append(data, b.upper...)
	return sha256.Sum256(data)
}

func (b queryBounds) token(lastKey []byte) string {
	digest := b.fingerprint()
	raw := make([]byte, 1, 1+sha256.Size+len(lastKey))
	raw[0] = queryTokenVersion
	raw = append(raw, digest[:]...)
	raw = append(raw, lastKey...)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (b queryBounds) resume(idx readyIndex, prefix []byte, token string) ([]byte, error) {
	if token == "" {
		return b.lower, nil
	}
	encoding := base64.RawURLEncoding.Strict()
	if len(token) > encoding.EncodedLen(1+sha256.Size+maxIndexKeyBytes) {
		return nil, document.ErrInvalidArgument
	}
	raw, err := encoding.DecodeString(token)
	if err != nil || len(raw) <= 1+sha256.Size || raw[0] != queryTokenVersion {
		return nil, document.ErrInvalidArgument
	}
	digest := b.fingerprint()
	last := raw[1+sha256.Size:]
	if !bytes.Equal(raw[1:1+sha256.Size], digest[:]) ||
		bytes.Compare(last, b.lower) < 0 || bytes.Compare(last, b.upper) >= 0 {
		return nil, document.ErrInvalidArgument
	}
	if _, err := idx.entryID(prefix, last); err != nil {
		return nil, document.ErrInvalidArgument
	}
	// A zero byte sorts after this key and before every permitted document ID continuation.
	return append(last, 0), nil
}

func (s *Store) Query(ctx context.Context, request document.Query, page *document.Page) error {
	var work *documentDecodeWork
	if s.observer != nil {
		work = &documentDecodeWork{}
	}
	started := s.observationStart()
	idx, snapshot, err := s.indexSnapshot(ctx, request.Collection, request.Index, work)
	s.observePhase("Query", "snapshot", started)
	if err != nil {
		return err
	}
	defer snapshot.Close()
	prefix := idx.prefix()
	bounds, err := idx.bounds(prefix, request)
	if err != nil {
		return err
	}
	lower, err := bounds.resume(idx, prefix, request.PageToken)
	if err != nil {
		return err
	}
	var entries, documents int
	var readTime, pageTime time.Duration
	if work != nil {
		started := time.Now()
		defer func() {
			// The scan interval also includes iterator setup and key handling.
			scanTime := time.Since(started) - readTime - pageTime
			s.observer.ObserveStoragePhase("Query", "index_scan", scanTime)
			s.observer.ObserveStoragePhase("Query", "document_read", readTime)
			// The remainder includes typed key preparation, Tarp's fetch and
			// value delivery, and the typed wrapper around the codec.
			s.observer.ObserveStoragePhase("Query", "value_fetch", readTime-work.decode-work.validation)
			s.observer.ObserveStoragePhase("Query", "document_decode", work.decode)
			s.observer.ObserveStoragePhase("Query", "document_validate", work.validation)
			s.observer.ObserveStoragePhase("Query", "page", pageTime)
			s.observer.ObserveQueryWork(entries, documents, work.bytes)
		}()
	}
	var last []byte
	for key, err := range snapshot.KeysRange(ctx, lower, bounds.upper) {
		if err != nil {
			return s.storageError(err)
		}
		entries++
		if page.Full() {
			page.NextToken = bounds.token(last)
			break
		}
		id, err := idx.entryID(prefix, key)
		if err != nil {
			return err
		}
		docKey := document.Key{Collection: request.Collection, ID: id}
		readStarted := s.observationStart()
		doc, err := snapshot.GetContext(ctx, storageKey(docKey))
		accumulateElapsed(readStarted, &readTime)
		documents++
		if err != nil {
			if errors.Is(err, tarp.ErrNotFound) {
				return errors.New("stored index references a missing document")
			}
			return s.storageError(err)
		}
		if err := validateDocumentIdentity(docKey, doc); err != nil {
			return err
		}
		pageStarted := s.observationStart()
		kept, err := page.Add(doc)
		accumulateElapsed(pageStarted, &pageTime)
		if err != nil {
			return err
		}
		if !kept {
			page.NextToken = bounds.token(last)
			break
		}
		last = key
	}
	return nil
}

func (s *Store) indexSnapshot(ctx context.Context, collection, name string, work *documentDecodeWork) (readyIndex, *tarp.TypedSnapshot[[]byte, *document.Document], error) {
	if err := ctx.Err(); err != nil {
		return readyIndex{}, nil, err
	}
	if s.Fenced() {
		return readyIndex{}, nil, document.ErrUnavailable
	}
	documents := s.documents
	if work != nil {
		var err error
		documents, err = tarp.Bind(s.db, tarp.BytesCodec{}, instrumentedDocumentCodec{work: work})
		if err != nil {
			return readyIndex{}, nil, s.storageError(err)
		}
	}
	// Keep the catalog selection and the Tarp snapshot on the same side of
	// publication. The snapshot pins old entries after the catalog changes.
	s.indexMu.RLock()
	defer s.indexMu.RUnlock()
	idx, ok := s.indexes.find(collection, name)
	if !ok {
		return readyIndex{}, nil, fmt.Errorf("index %q: %w", name, document.ErrIndexNotReady)
	}
	snapshot, err := s.readSnapshotFrom(ctx, documents)
	return idx, snapshot, err
}

// A timed view retains the ordinary typed Snapshot and document decoder.
// Query consumes it serially, so its work totals are local to the request.
type instrumentedDocumentCodec struct {
	documentCodec
	work *documentDecodeWork
}

func (c instrumentedDocumentCodec) Decode(data []byte) (*document.Document, error) {
	return c.documentCodec.decode(data, c.work)
}
