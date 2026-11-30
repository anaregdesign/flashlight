package tarpstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"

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
		if err := value.Validate(fields[i].Type); err != nil {
			return queryBounds{}, err
		}
		base = appendIndexScalar(base, value)
	}
	lower, upper := tarp.PrefixRange(base)
	if interval := request.NextRange; interval != nil {
		field := fields[n].Type
		if interval.Lower != nil {
			if err := interval.Lower.Validate(field); err != nil {
				return queryBounds{}, err
			}
			lower = appendIndexScalar(bytes.Clone(base), *interval.Lower)
		}
		if interval.Upper != nil {
			if err := interval.Upper.Validate(field); err != nil {
				return queryBounds{}, err
			}
			upper = appendIndexScalar(bytes.Clone(base), *interval.Upper)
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

type queryWorkObserver interface {
	ObserveQueryWork(entries, documents int)
}

func (s *Store) Query(ctx context.Context, request document.Query) (document.Page, error) {
	if err := ctx.Err(); err != nil {
		return document.Page{}, err
	}
	if s.Fenced() {
		return document.Page{}, document.ErrUnavailable
	}
	idx, ok := s.indexes.find(request.Collection, request.Index)
	if !ok {
		return document.Page{}, fmt.Errorf("index %q: %w", request.Index, document.ErrIndexNotReady)
	}
	prefix := idx.prefix()
	bounds, err := idx.bounds(prefix, request)
	if err != nil {
		return document.Page{}, err
	}
	lower, err := bounds.resume(idx, prefix, request.PageToken)
	if err != nil {
		return document.Page{}, err
	}
	snapshot, err := s.readSnapshot(ctx)
	if err != nil {
		return document.Page{}, err
	}
	defer snapshot.Close()

	var entries, documents int
	if observer, ok := s.observer.(queryWorkObserver); ok {
		defer func() { observer.ObserveQueryWork(entries, documents) }()
	}
	var page document.Page
	var last []byte
	for key, err := range snapshot.KeysRange(ctx, lower, bounds.upper) {
		if err != nil {
			return document.Page{}, s.storageError(err)
		}
		entries++
		if len(page.Documents) == int(request.PageSize) {
			page.NextToken = bounds.token(last)
			break
		}
		id, err := idx.entryID(prefix, key)
		if err != nil {
			return document.Page{}, err
		}
		docKey := document.Key{Collection: request.Collection, ID: id}
		raw, err := snapshot.GetContext(ctx, storageKey(docKey))
		documents++
		if err != nil {
			if errors.Is(err, tarp.ErrNotFound) {
				return document.Page{}, errors.New("stored index references a missing document")
			}
			return document.Page{}, s.storageError(err)
		}
		doc, err := decode(docKey, raw)
		if err != nil {
			return document.Page{}, err
		}
		if !page.Add(doc, request.PageSize) {
			page.NextToken = bounds.token(last)
			break
		}
		last = key
	}
	return page, nil
}
