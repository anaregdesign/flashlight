package hitchstore

import (
	"bytes"
	"errors"
	"fmt"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

const (
	indexEntryPrefix = 3
	maxIndexKeyBytes = 3 + document.MaxCollectionBytes + document.MaxIndexNameBytes +
		document.MaxIndexFields*max(maxIndexStringKeyBytes, maxIndexDecimalKeyBytes) + document.MaxIDBytes
)

type readyIndex struct {
	definition document.IndexDefinition
}

type indexCatalog map[string]map[string]readyIndex

func buildCatalog(definitions []document.IndexDefinition) (indexCatalog, error) {
	catalog := make(indexCatalog)
	for _, def := range definitions {
		if err := def.ValidateForCreation(); err != nil {
			return nil, fmt.Errorf("index %q: %w", def.Name, err)
		}
		indexes := catalog[def.Collection]
		if indexes == nil {
			indexes = make(map[string]readyIndex)
			catalog[def.Collection] = indexes
		}
		if _, exists := indexes[def.Name]; exists {
			return nil, fmt.Errorf("repeated index %q in collection %q: %w", def.Name, def.Collection, document.ErrInvalidArgument)
		}
		if len(indexes) == document.MaxIndexes {
			return nil, fmt.Errorf("too many indexes in collection %q: %w", def.Collection, document.ErrResourceLimit)
		}
		indexes[def.Name] = readyIndex{definition: def}
	}
	return catalog, nil
}

func (idx readyIndex) prefix() []byte {
	collection, name := idx.definition.Collection, idx.definition.Name
	key := make([]byte, 0, 3+len(collection)+len(name))
	key = append(key, indexEntryPrefix, byte(len(collection)))
	key = append(key, collection...)
	key = append(key, byte(len(name)))
	return append(key, name...)
}

var errInvalidIndexKey = errors.New("invalid stored index key")

// entryID validates a complete encoded tuple and separates its document ID.
func (idx readyIndex) entryID(prefix, key []byte) (string, error) {
	if len(key) > maxIndexKeyBytes || !bytes.HasPrefix(key, prefix) {
		return "", errInvalidIndexKey
	}
	tail := key[len(prefix):]
	for _, field := range idx.definition.Fields {
		length, err := indexScalarSize(tail, field.Type)
		if err != nil {
			return "", err
		}
		tail = tail[length:]
	}
	id := string(tail)
	if !(document.Key{Collection: idx.definition.Collection, ID: id}).Valid() {
		return "", errInvalidIndexKey
	}
	return id, nil
}

func (idx readyIndex) entryKey(body *flashlightv1.MapValue, id string) ([]byte, error) {
	var values [document.MaxIndexFields]document.Scalar
	return idx.entryKeyForValues(idx.fieldValues(body, values[:]), id)
}

func (idx readyIndex) fieldValues(body *flashlightv1.MapValue, values []document.Scalar) []document.Scalar {
	for i, field := range idx.definition.Fields {
		value, ok := document.IndexFieldValue(body, field)
		if !ok {
			return nil
		}
		values[i] = value
	}
	return values[:len(idx.definition.Fields)]
}

func (idx readyIndex) entryKeyForValues(values []document.Scalar, id string) ([]byte, error) {
	if len(values) == 0 {
		return nil, nil
	}
	key := idx.prefix()
	for i, field := range idx.definition.Fields {
		var err error
		key, err = appendIndexScalar(key, field.Type, values[i])
		if err != nil {
			return nil, fmt.Errorf("index %q field %d: %w", idx.definition.Name, i+1, err)
		}
	}
	key = append(key, id...)
	return key, nil
}
