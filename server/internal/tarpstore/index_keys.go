package tarpstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

const (
	indexMetadataPrefix = 2
	indexEntryPrefix    = 3
	generationBytes     = 16
	maxIndexKeyBytes    = 3 + document.MaxCollectionBytes + document.MaxIndexNameBytes + generationBytes +
		document.MaxIndexFields*max(maxIndexStringKeyBytes, maxIndexDecimalKeyBytes) + document.MaxIDBytes
)

type indexGeneration [generationBytes]byte

type readyIndex struct {
	definition document.IndexDefinition
	generation indexGeneration
}

func indexMetadataKey(collection, name string) []byte {
	return indexNameKey(indexMetadataPrefix, collection, name)
}

func indexNameKey(namespace byte, collection, name string) []byte {
	key := make([]byte, 0, 3+len(collection)+len(name)+generationBytes)
	key = append(key, namespace, byte(len(collection)))
	key = append(key, collection...)
	key = append(key, byte(len(name)))
	return append(key, name...)
}

func (idx readyIndex) prefix() []byte {
	key := indexNameKey(indexEntryPrefix, idx.definition.Collection, idx.definition.Name)
	return append(key, idx.generation[:]...)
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

func (s *Store) addIndexChanges(ctx context.Context, batch *tarp.WriteBatch, key document.Key, oldBody, newBody *flashlightv1.MapValue, pendingErr *error) error {
	// Publication also takes the mutation gate, so this catalog stays stable
	// through the foreground batch commit.
	indexes := s.indexes[key.Collection]
	pending := s.pendingIndex
	building := pending != nil && pending.err == nil && *pendingErr == nil && pending.index.definition.Collection == key.Collection
	if len(indexes) == 0 && !building {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var oldFields, newFields [document.MaxIndexFields]document.Scalar
	for _, idx := range indexes {
		oldValues := idx.fieldValues(oldBody, oldFields[:])
		newValues := idx.fieldValues(newBody, newFields[:])
		if err := idx.updateEntry(batch, oldValues, newValues, key.ID, false); err != nil {
			return err
		}
	}
	if building {
		// An old value may violate a definition that has not been published.
		// Replacing or deleting it must remain possible during the build.
		oldValues := pending.index.fieldValues(oldBody, oldFields[:])
		newValues := pending.index.fieldValues(newBody, newFields[:])
		if err := pending.index.updateEntry(batch, oldValues, newValues, key.ID, true); err != nil {
			*pendingErr = err
		}
	}
	return nil
}

func (idx readyIndex) updateEntry(batch *tarp.WriteBatch, oldValues, newValues []document.Scalar, id string, pending bool) error {
	if slices.Equal(oldValues, newValues) {
		// Equal tuples use the same key, but new values still have to satisfy
		// the definition, including when an index is being built.
		for i, value := range newValues {
			if err := value.Validate(idx.definition.Fields[i].Type); err != nil {
				return fmt.Errorf("index %q field %d: %w", idx.definition.Name, i+1, err)
			}
		}
		return nil
	}
	oldKey, err := idx.entryKeyForValues(oldValues, id)
	if err != nil && !pending {
		return err
	}
	newKey, err := idx.entryKeyForValues(newValues, id)
	if err != nil {
		return err
	}
	changeIndexEntry(batch, oldKey, newKey)
	return nil
}

func changeIndexEntry(batch *tarp.WriteBatch, oldKey, newKey []byte) {
	if bytes.Equal(oldKey, newKey) {
		return
	}
	if len(oldKey) != 0 {
		batch.Delete(oldKey)
	}
	if len(newKey) != 0 {
		batch.Put(newKey, nil)
	}
}
