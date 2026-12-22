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
	MaxBatchGetKeys = 64
)

// Store reads committed records and atomically applies validated operations.
type Store interface {
	Count(context.Context, Query) (uint64, error)
	WatchChanges(context.Context, Subscription, bool, func(Delivery) error) error
	AckChanges(context.Context, Subscription, []byte) (uint64, error)
	Get(context.Context, Key) (*Document, error)
	BatchGet(context.Context, []Key) iter.Seq2[LookupResult, error]
	List(ctx context.Context, collection, afterID string, page *Page) (resumeAfter string, err error)
	Query(context.Context, Query, *Page) error
	Apply(context.Context, []Operation) (*UpdateTime, error)
}

type Service struct {
	namespace string
	store     Store
}

func NewService(namespace string, store Store) *Service {
	return &Service{namespace: namespace, store: store}
}

func (s *Service) Get(ctx context.Context, key Key) (*Document, error) {
	if !key.Valid() {
		return nil, ErrInvalidArgument
	}
	return s.store.Get(ctx, key)
}

func (s *Service) BatchGet(ctx context.Context, keys []Key) (iter.Seq2[LookupResult, error], error) {
	if len(keys) > MaxBatchGetKeys {
		return nil, ErrResourceLimit
	}
	for i, key := range keys {
		if !key.Valid() {
			return nil, fmt.Errorf("key %d is invalid: %w", i, ErrInvalidArgument)
		}
	}
	return s.store.BatchGet(ctx, keys), nil
}

func (s *Service) List(ctx context.Context, collection, pageToken string, pageSize uint32, budget *PageBudget) (Page, error) {
	if !validName(collection, MaxCollectionBytes) {
		return Page{}, ErrInvalidArgument
	}
	page, err := newPage(pageSize, budget)
	if err != nil {
		return Page{}, err
	}
	after, err := readPageToken(s.namespace+"/"+collection, pageToken)
	if err != nil {
		return Page{}, err
	}

	last, err := s.store.List(ctx, collection, after, &page)
	if err != nil {
		return Page{}, err
	}
	if last != "" {
		page.NextToken = encodePageToken(s.namespace+"/"+collection, last)
	}
	return page, nil
}

func (s *Service) Apply(ctx context.Context, operations []Operation) (*UpdateTime, error) {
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
		if !op.Precondition.valid() || op.Kind == Check && op.Precondition == nil {
			return nil, fmt.Errorf("operation %d has an invalid precondition: %w", i, ErrInvalidArgument)
		}
		if op.ExpireTime != nil && (op.Kind != Put || op.UpdateMask != nil || !op.ExpireTime.Valid()) {
			return nil, fmt.Errorf("operation %d has an invalid Document TTL: %w", i, ErrInvalidArgument)
		}
		switch op.Kind {
		case Put:
			var err error
			if op.UpdateMask == nil {
				err = ValidateBody(op.Body)
			} else {
				if err := op.UpdateMask.ValidateUpdate(); err != nil {
					return nil, fmt.Errorf("operation %d has an invalid update mask: %w", i, err)
				}
				err = validateObject(op.Body, 1)
			}
			if err != nil {
				return nil, fmt.Errorf("operation %d has an invalid body: %w", i, err)
			}
		case Delete, Check:
			if op.Body != nil || op.UpdateMask != nil {
				return nil, fmt.Errorf("operation %d has a body or update mask: %w", i, ErrInvalidArgument)
			}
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
	if len(token) > encoding.EncodedLen(len(collection)+1+MaxIDBytes) {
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
