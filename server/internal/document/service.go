package document

import (
	"context"
	"encoding/base64"
	"fmt"
	"iter"
	"strings"
)

const (
	MaxOperations   = 32
	MaxMessageBytes = 4 << 20
	DefaultPageSize = 50
	MaxPageSize     = 100

	// Leave room for base64 expansion and per-document metadata on JSON calls.
	maxPageBodyBytes = (3 << 20) - (64 << 10)
)

// Store reads committed snapshots and atomically applies validated operations.
type Store interface {
	Get(context.Context, Key) (Document, error)
	Scan(ctx context.Context, collection, afterID string) iter.Seq2[Document, error]
	Query(context.Context, Query) (Page, error)
	Apply(context.Context, []Operation) ([]Revision, error)
}

type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Get(ctx context.Context, key Key) (Document, error) {
	if !key.Valid() {
		return Document{}, ErrInvalidArgument
	}
	return s.store.Get(ctx, key)
}

type Page struct {
	Documents []Document
	NextToken string
	bodyBytes int
}

// Add appends a document only when there is room within the count and wire-size budgets.
func (p *Page) Add(doc Document, limit uint32) bool {
	if len(p.Documents) >= int(limit) || p.bodyBytes+len(doc.Body) > maxPageBodyBytes {
		return false
	}
	p.Documents = append(p.Documents, doc)
	p.bodyBytes += len(doc.Body)
	return true
}

func (s *Service) List(ctx context.Context, collection, pageToken string, pageSize uint32) (Page, error) {
	if !validName(collection, MaxCollectionBytes) {
		return Page{}, ErrInvalidArgument
	}
	if pageSize > MaxPageSize {
		return Page{}, ErrResourceLimit
	}
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	after, err := readPageToken(collection, pageToken)
	if err != nil {
		return Page{}, err
	}

	var page Page
	for doc, err := range s.store.Scan(ctx, collection, after) {
		if err != nil {
			return Page{}, err
		}
		if !page.Add(doc, pageSize) {
			last := page.Documents[len(page.Documents)-1].Key.ID
			page.NextToken = encodePageToken(collection, last)
			break
		}
	}
	return page, nil
}

func (s *Service) Apply(ctx context.Context, operations []Operation) ([]Revision, error) {
	if len(operations) == 0 {
		return nil, ErrInvalidArgument
	}
	if len(operations) > MaxOperations {
		return nil, ErrResourceLimit
	}

	keys := make(map[Key]struct{}, len(operations))
	for i, op := range operations {
		if !op.Key.Valid() {
			return nil, fmt.Errorf("operation %d has an invalid key: %w", i, ErrInvalidArgument)
		}
		if _, duplicate := keys[op.Key]; duplicate {
			return nil, fmt.Errorf("operation %d repeats a key: %w", i, ErrInvalidArgument)
		}
		keys[op.Key] = struct{}{}
		switch op.Kind {
		case PutIfAbsent, PutIfRevisionMatches:
			if err := validateBody(op.Body); err != nil {
				return nil, fmt.Errorf("operation %d has an invalid body: %w", i, err)
			}
		case Delete:
		default:
			return nil, fmt.Errorf("operation %d has an invalid change: %w", i, ErrInvalidArgument)
		}
	}
	return s.store.Apply(ctx, operations)
}

func encodePageToken(collection, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(collection + ":" + id))
}

func readPageToken(collection, token string) (string, error) {
	if token == "" {
		return "", nil
	}
	encoding := base64.RawURLEncoding.Strict()
	if len(token) > encoding.EncodedLen(MaxCollectionBytes+1+MaxIDBytes) {
		return "", ErrInvalidArgument
	}
	raw, err := encoding.DecodeString(token)
	if err != nil {
		return "", ErrInvalidArgument
	}
	tokenCollection, id, ok := strings.Cut(string(raw), ":")
	if !ok || tokenCollection != collection || !validName(id, MaxIDBytes) {
		return "", ErrInvalidArgument
	}
	return id, nil
}
