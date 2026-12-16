package hitchstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"

	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const queryTokenVersion byte = 1

type queryBounds struct {
	lower []byte
	upper []byte
	scope []byte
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
	lower, upper := base, prefixEnd(base)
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
		if bytes.Compare(lower, upper) > 0 {
			return queryBounds{}, fmt.Errorf("range lower bound must not exceed the upper bound: %w", document.ErrInvalidArgument)
		}
	}
	return queryBounds{lower: lower, upper: upper}, nil
}

func (b queryBounds) fingerprint() [sha256.Size]byte {
	data := make([]byte, 0, 4+len(b.lower)+len(b.upper)+len(b.scope))
	data = append(data, b.scope...)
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
	return afterKey(last), nil
}

func (s *Store) List(ctx context.Context, collection, afterID string, page *document.Page) (string, error) {
	prefix := collectionPrefix(collection)
	lower := prefix
	if afterID != "" {
		lower = afterKey(append(bytes.Clone(prefix), afterID...))
	}
	response, err := s.firstScanPage(ctx, lower, prefixEnd(prefix), page.Size())
	if err != nil {
		return "", err
	}
	var last string
	for _, record := range response.GetRecords() {
		if !bytes.HasPrefix(record.GetKey(), prefix) {
			return "", errors.New("Hitch list returned a key outside the collection")
		}
		key := document.Key{Collection: collection, ID: string(record.GetKey()[len(prefix):])}
		row, err := decodeRow(record, key, storageKey(key))
		if err != nil {
			return "", err
		}
		if row.live != nil {
			added, err := page.Add(row.live)
			if err != nil || !added {
				return last, err
			}
		}
		// A marker-only page must advance without scanning an unbounded
		// number of deleted keys in one List request.
		last = key.ID
	}
	if len(response.GetNextPageToken()) != 0 {
		return last, nil
	}
	return "", nil
}

func (s *Store) Query(ctx context.Context, request document.Query, page *document.Page) error {
	idx, ok := s.indexes[request.Collection][request.Index]
	if !ok || (idx.definition.Async && !request.AllowEventual) {
		return fmt.Errorf("index %q: %w", request.Index, document.ErrIndexNotReady)
	}
	prefix := idx.prefix()
	bounds, err := idx.bounds(prefix, request)
	if err != nil {
		return err
	}
	scope := sha256.Sum256(append(append([]byte(s.space.Name()), 0), s.catalog...))
	bounds.scope = scope[:]
	lower, err := bounds.resume(idx, prefix, request.PageToken)
	if err != nil {
		return err
	}
	if bytes.Equal(bounds.lower, bounds.upper) {
		return nil
	}
	response, err := s.firstScanPage(ctx, lower, bounds.upper, page.Size())
	if err != nil {
		return err
	}
	records := response.GetRecords()
	var documents, documentBytes int
	if s.observer != nil {
		defer func() {
			s.observer.ObserveQueryWork(len(records), documents, documentBytes)
		}()
	}
	var last []byte
	for _, record := range records {
		key := record.GetKey()
		id, err := idx.entryID(prefix, key)
		if err != nil {
			return err
		}
		docKey := document.Key{Collection: request.Collection, ID: id}
		doc, err := decodeRecord(record, docKey, key)
		documents++
		documentBytes += len(record.GetValue())
		if err != nil {
			return err
		}
		expected, err := idx.entryKey(&pb.MapValue{Fields: doc.Fields}, id)
		if err != nil || !bytes.Equal(expected, key) {
			return errors.New("stored covering Document does not match the index tuple")
		}
		kept, err := page.Add(doc)
		if err != nil {
			return err
		}
		if !kept {
			page.NextToken = bounds.token(last)
			return nil
		}
		last = key
	}
	if len(response.GetNextPageToken()) != 0 {
		page.NextToken = bounds.token(last)
	}
	return nil
}

func (s *Store) firstScanPage(ctx context.Context, lower, upper []byte, count uint32) (*hitch.ScanResponse, error) {
	request := &hitch.ScanRequest{Range: &hitch.KeyRange{Start: lower, End: upper}, Limit: count}
	for {
		response, err := s.space.Scan(ctx, request)
		if err != nil {
			return nil, storageError(err)
		}
		token := response.GetNextPageToken()
		if len(response.GetRecords()) != 0 || len(token) == 0 {
			return response, nil
		}
		if bytes.Equal(request.PageToken, token) {
			return nil, errors.New("Hitch scan did not advance")
		}
		// Empty shard pages can advance; never combine rows from distinct cuts.
		request.PageToken = token
	}
}
