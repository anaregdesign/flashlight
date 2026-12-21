package document

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

const (
	MaxIndexNameBytes    = 64
	MaxIndexes           = 8
	MaxIndexFields       = 4
	MaxIndexStringBytes  = 1024
	MaxIndexDecimalBytes = 1024
	MaxFieldPathBytes    = 1024
)

var ErrIndexNotReady = errors.New("index is not ready")

type FieldType string

const (
	StringField    FieldType = "string"
	Int64Field     FieldType = "int64"
	Uint64Field    FieldType = "uint64"
	DoubleField    FieldType = "double"
	BoolField      FieldType = "bool"
	DateField      FieldType = "date"
	TimestampField FieldType = "timestamp"
	DecimalField   FieldType = "decimal"
	NullField      FieldType = "null"
)

func (t FieldType) valid() bool {
	switch t {
	case StringField, Int64Field, Uint64Field, DoubleField, BoolField, DateField, TimestampField, DecimalField, NullField:
		return true
	default:
		return false
	}
}

type IndexField struct {
	Path []string  `json:"path"`
	Type FieldType `json:"type"`
}

type IndexDefinition struct {
	Collection string       `json:"collection"`
	Name       string       `json:"name"`
	Fields     []IndexField `json:"fields"`
	Async      bool         `json:"async,omitempty"`
	Count      bool         `json:"count,omitempty"`
}

// Validate checks the structure of an index definition, including stored definitions.
func (d IndexDefinition) Validate() error {
	if err := ValidateIndexName(d.Collection, d.Name); err != nil {
		return err
	}
	if d.Count && !d.Async {
		return fmt.Errorf("a materialized count requires an asynchronous index: %w", ErrInvalidArgument)
	}
	if len(d.Fields) == 0 || len(d.Fields) > MaxIndexFields {
		return fmt.Errorf("index must have 1 to %d fields: %w", MaxIndexFields, ErrInvalidArgument)
	}
	for i, field := range d.Fields {
		if !field.Type.valid() {
			return fmt.Errorf("invalid index field %d: %w", i+1, ErrInvalidArgument)
		}
		if err := ValidateFieldPath(field.Path); err != nil {
			return fmt.Errorf("index field %d: %w", i+1, err)
		}
		for _, previous := range d.Fields[:i] {
			if slices.Equal(previous.Path, field.Path) {
				return fmt.Errorf("index field %d repeats a path: %w", i+1, ErrInvalidArgument)
			}
		}
	}
	return nil
}

// ValidateForCreation checks that a structurally valid index can match documents.
func (d IndexDefinition) ValidateForCreation() error {
	if err := d.Validate(); err != nil {
		return err
	}
	for i, field := range d.Fields {
		for j, previous := range d.Fields[:i] {
			// An indexed field must be a scalar, so it cannot also be a map
			// that contains another indexed field.
			commonLength := min(len(previous.Path), len(field.Path))
			if slices.Equal(previous.Path[:commonLength], field.Path[:commonLength]) {
				return fmt.Errorf("index fields %d and %d have overlapping paths: %w", j+1, i+1, ErrInvalidArgument)
			}
		}
	}
	return nil
}

// ValidateFieldPath checks the depth and UTF-8 byte count of literal map keys.
// An empty segment addresses a map key whose name is empty.
func ValidateFieldPath(segments []string) error {
	if len(segments) == 0 {
		return fmt.Errorf("field path must contain at least one segment: %w", ErrInvalidArgument)
	}
	if len(segments) > MaxValueDepth {
		return fmt.Errorf("field path exceeds %d segments: %w", MaxValueDepth, ErrResourceLimit)
	}
	pathBytes := 0
	for _, segment := range segments {
		if !utf8.ValidString(segment) {
			return fmt.Errorf("field path contains invalid UTF-8: %w", ErrInvalidArgument)
		}
		pathBytes += len(segment)
		if pathBytes > MaxFieldPathBytes {
			return fmt.Errorf("field path exceeds %d bytes: %w", MaxFieldPathBytes, ErrResourceLimit)
		}
	}
	return nil
}

func ValidateIndexName(collection, index string) error {
	if !validName(collection, MaxCollectionBytes) {
		return fmt.Errorf("invalid collection name: %w", ErrInvalidArgument)
	}
	if !validName(index, MaxIndexNameBytes) {
		return fmt.Errorf("invalid index name: %w", ErrInvalidArgument)
	}
	return nil
}

type QueryRange struct {
	Lower *Scalar
	Upper *Scalar
}

type Query struct {
	Collection    string
	Index         string
	EqualPrefix   []Scalar
	NextRange     *QueryRange
	PageSize      uint32
	PageToken     string
	AllowEventual bool
}

func (s *Service) Query(ctx context.Context, query Query, budget *PageBudget) (Page, error) {
	if err := ValidateIndexName(query.Collection, query.Index); err != nil {
		return Page{}, err
	}
	if len(query.EqualPrefix) > MaxIndexFields ||
		(len(query.EqualPrefix) == 0 && query.NextRange == nil) ||
		(query.NextRange != nil && query.NextRange.Lower == nil && query.NextRange.Upper == nil) {
		return Page{}, ErrInvalidArgument
	}
	page, err := newPage(query.PageSize, budget)
	if err != nil {
		return Page{}, err
	}
	if err := s.store.Query(ctx, query, &page); err != nil {
		return Page{}, err
	}
	return page, nil
}
