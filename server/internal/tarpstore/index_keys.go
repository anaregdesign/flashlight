package tarpstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

const (
	indexMetadataPrefix = 2
	indexEntryPrefix    = 3
	generationBytes     = 16
	maxIndexKeyBytes    = 3 + document.MaxCollectionBytes + document.MaxIndexNameBytes + generationBytes +
		document.MaxIndexFields*(2*document.MaxIndexStringBytes+2) + document.MaxIDBytes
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

func appendIndexScalar(dst []byte, value document.Scalar) []byte {
	if value.Type == document.StringField {
		encoded, _ := (tarp.OrderedStringCodec{}).Encode(value.String)
		return append(dst, encoded...)
	}
	encoded, _ := (tarp.OrderedInt64Codec{}).Encode(value.Int64)
	return append(dst, encoded...)
}

var errInvalidIndexKey = errors.New("invalid stored index key")

// entryID validates a complete encoded tuple and separates its document ID.
func (idx readyIndex) entryID(prefix, key []byte) (string, error) {
	if len(key) > maxIndexKeyBytes || !bytes.HasPrefix(key, prefix) {
		return "", errInvalidIndexKey
	}
	tail := key[len(prefix):]
	for _, field := range idx.definition.Fields {
		switch field.Type {
		case document.StringField:
			n := bytes.Index(tail, []byte{0, 0})
			if n < 0 || n > 2*document.MaxIndexStringBytes {
				return "", errInvalidIndexKey
			}
			text, err := (tarp.OrderedStringCodec{}).Decode(tail[:n+2])
			if err != nil || (document.Scalar{Type: field.Type, String: text}).Validate(field.Type) != nil {
				return "", errInvalidIndexKey
			}
			tail = tail[n+2:]
		case document.Int64Field:
			if len(tail) < 8 {
				return "", errInvalidIndexKey
			}
			tail = tail[8:]
		}
	}
	id := string(tail)
	if !(document.Key{Collection: idx.definition.Collection, ID: id}).Valid() {
		return "", errInvalidIndexKey
	}
	return id, nil
}

func indexObject(body []byte) (map[string]any, error) {
	if body == nil {
		return nil, nil
	}
	var obj map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&obj); err != nil || obj == nil {
		return nil, errors.New("invalid stored index document")
	}
	return obj, nil
}

func (idx readyIndex) entryKey(obj map[string]any, id string) ([]byte, error) {
	var values [document.MaxIndexFields]document.Scalar
	for i, field := range idx.definition.Fields {
		value, ok := indexFieldValue(obj, field)
		if !ok {
			return nil, nil
		}
		values[i] = value
	}
	key := idx.prefix()
	for _, value := range values[:len(idx.definition.Fields)] {
		if len(value.String) > document.MaxIndexStringBytes {
			return nil, fmt.Errorf("index %q has a string exceeding %d bytes: %w",
				idx.definition.Name, document.MaxIndexStringBytes, document.ErrResourceLimit)
		}
		key = appendIndexScalar(key, value)
	}
	key = append(key, id...)
	return key, nil
}

func indexFieldValue(obj map[string]any, field document.IndexField) (document.Scalar, bool) {
	for _, segment := range field.Path[:len(field.Path)-1] {
		nested, ok := obj[segment].(map[string]any)
		if !ok {
			return document.Scalar{}, false
		}
		obj = nested
	}
	value := obj[field.Path[len(field.Path)-1]]
	switch field.Type {
	case document.StringField:
		text, ok := value.(string)
		return document.Scalar{Type: field.Type, String: text}, ok
	case document.Int64Field:
		number, ok := value.(json.Number)
		if !ok {
			return document.Scalar{}, false
		}
		integer, err := number.Int64()
		return document.Scalar{Type: field.Type, Int64: integer}, err == nil
	default:
		return document.Scalar{}, false
	}
}

func (s *Store) addIndexChanges(ctx context.Context, batch *tarp.WriteBatch, key document.Key, oldBody, newBody []byte, pendingErr *error) error {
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
	oldObj, err := indexObject(oldBody)
	if err != nil {
		return err
	}
	newObj, err := indexObject(newBody)
	if err != nil {
		return err
	}
	for _, idx := range indexes {
		oldKey, err := idx.entryKey(oldObj, key.ID)
		if err != nil {
			return err
		}
		newKey, err := idx.entryKey(newObj, key.ID)
		if err != nil {
			return err
		}
		changeIndexEntry(batch, oldKey, newKey)
	}
	if building {
		// An old value may violate a definition that has not been published.
		// Replacing or deleting it must remain possible during the build.
		oldKey, _ := pending.index.entryKey(oldObj, key.ID)
		newKey, err := pending.index.entryKey(newObj, key.ID)
		if err != nil {
			*pendingErr = err
		} else {
			changeIndexEntry(batch, oldKey, newKey)
		}
	}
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
