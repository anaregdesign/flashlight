package document

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

const (
	MaxIndexNameBytes   = 64
	MaxIndexes          = 8
	MaxIndexFields      = 4
	MaxIndexStringBytes = 1024
	MaxFieldPathBytes   = 1024
)

var ErrIndexNotReady = errors.New("index is not ready")

type FieldType string

const (
	StringField FieldType = "string"
	Int64Field  FieldType = "int64"
)

type IndexField struct {
	Path []string  `json:"path"`
	Type FieldType `json:"type"`
}

type IndexDefinition struct {
	Collection string       `json:"collection"`
	Name       string       `json:"name"`
	Fields     []IndexField `json:"fields"`
}

func (d IndexDefinition) Validate() error {
	if err := ValidateIndexName(d.Collection, d.Name); err != nil {
		return err
	}
	if len(d.Fields) == 0 || len(d.Fields) > MaxIndexFields {
		return fmt.Errorf("index must have 1 to %d fields: %w", MaxIndexFields, ErrInvalidArgument)
	}
	for i, field := range d.Fields {
		if len(field.Path) == 0 || len(field.Path) > MaxJSONDepth ||
			(field.Type != StringField && field.Type != Int64Field) {
			return fmt.Errorf("invalid index field %d: %w", i+1, ErrInvalidArgument)
		}
		pathBytes := 0
		for _, segment := range field.Path {
			if !utf8.ValidString(segment) {
				return fmt.Errorf("invalid UTF-8 in index field %d: %w", i+1, ErrInvalidArgument)
			}
			pathBytes += len(segment)
			if pathBytes > MaxFieldPathBytes {
				return fmt.Errorf("index field %d exceeds %d path bytes: %w", i+1, MaxFieldPathBytes, ErrResourceLimit)
			}
		}
		for _, previous := range d.Fields[:i] {
			if slices.Equal(previous.Path, field.Path) {
				return fmt.Errorf("index field %d repeats a path: %w", i+1, ErrInvalidArgument)
			}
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

type Scalar struct {
	Type   FieldType
	String string
	Int64  int64
}

func (s Scalar) Validate(field FieldType) error {
	if s.Type != field {
		return fmt.Errorf("expected %s query operand: %w", field, ErrInvalidArgument)
	}
	if field == StringField {
		if !utf8.ValidString(s.String) {
			return ErrInvalidArgument
		}
		if len(s.String) > MaxIndexStringBytes {
			return fmt.Errorf("query operand exceeds %d string bytes: %w", MaxIndexStringBytes, ErrResourceLimit)
		}
	}
	return nil
}

type QueryRange struct {
	Lower *Scalar
	Upper *Scalar
}

type Query struct {
	Collection  string
	Index       string
	EqualPrefix []Scalar
	NextRange   *QueryRange
	PageSize    uint32
	PageToken   string
}

func (s *Service) Query(ctx context.Context, query Query, budget PageBudget) (Page, error) {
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
