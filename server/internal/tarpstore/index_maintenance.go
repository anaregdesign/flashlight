package tarpstore

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

const (
	indexManifestVersion = 1
	indexBatchSize       = 256
)

type indexManifest struct {
	Version    int                      `json:"version"`
	Definition document.IndexDefinition `json:"definition"`
	Ready      indexGeneration          `json:"ready,omitzero"`
	Pending    indexGeneration          `json:"pending,omitzero"`
	Retired    indexGeneration          `json:"retired,omitzero"`
}

func (m indexManifest) index(generation indexGeneration) readyIndex {
	return readyIndex{definition: m.Definition, generation: generation}
}

func decodeIndexManifest(key, value []byte) (indexManifest, error) {
	var m indexManifest
	if err := json.Unmarshal(value, &m); err != nil {
		return m, fmt.Errorf("decode index metadata: %w", err)
	}
	if m.Version != indexManifestVersion {
		return m, errors.New("unsupported index metadata version")
	}
	if err := m.Definition.Validate(); err != nil {
		return m, fmt.Errorf("invalid stored index definition: %w", err)
	}
	zero := indexGeneration{}
	if !bytes.Equal(key, indexMetadataKey(m.Definition.Collection, m.Definition.Name)) ||
		(m.Ready == zero && m.Pending == zero && m.Retired == zero) ||
		(m.Pending != zero && (m.Ready == m.Pending || m.Retired != zero)) ||
		(m.Retired != zero && m.Retired == m.Ready) {
		return m, errors.New("invalid stored index generation")
	}
	return m, nil
}

type indexCatalog map[string][]readyIndex

func (c indexCatalog) find(collection, name string) (readyIndex, bool) {
	for _, idx := range c[collection] {
		if idx.definition.Name == name {
			return idx, true
		}
	}
	return readyIndex{}, false
}

func (c indexCatalog) definitions() []document.IndexDefinition {
	definitions := make([]document.IndexDefinition, 0)
	for _, indexes := range c {
		for _, idx := range indexes {
			definitions = append(definitions, idx.definition)
		}
	}
	slices.SortFunc(definitions, func(a, b document.IndexDefinition) int {
		if compared := cmp.Compare(a.Collection, b.Collection); compared != 0 {
			return compared
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return definitions
}

func readIndexCatalog(ctx context.Context, db *tarp.DB) (indexCatalog, error) {
	catalog := make(indexCatalog)
	lower, upper := tarp.PrefixRange([]byte{indexMetadataPrefix})
	for entry, err := range db.ScanRange(ctx, lower, upper) {
		if err != nil {
			return nil, err
		}
		m, err := decodeIndexManifest(entry.Key, entry.Value)
		if err != nil {
			return nil, err
		}
		if m.Ready == (indexGeneration{}) {
			continue
		}
		collection := m.Definition.Collection
		if len(catalog[collection]) >= document.MaxIndexes {
			return nil, errors.New("stored collection exceeds the ready index limit")
		}
		catalog[collection] = append(catalog[collection], m.index(m.Ready))
	}
	return catalog, nil
}

func (o Options) CreateIndex(ctx context.Context, dir string, def document.IndexDefinition) error {
	if err := def.Validate(); err != nil {
		return err
	}
	return o.withOfflineIndexDB(ctx, dir, func(db *tarp.DB) error {
		catalog, err := readIndexCatalog(ctx, db)
		if err != nil {
			return err
		}
		if _, exists := catalog.find(def.Collection, def.Name); exists {
			return fmt.Errorf("index %q: %w", def.Name, document.ErrAlreadyExists)
		}
		if len(catalog[def.Collection]) >= document.MaxIndexes {
			return fmt.Errorf("collection already has %d indexes: %w", document.MaxIndexes, document.ErrResourceLimit)
		}
		m, err := readIndexManifest(ctx, db, def.Collection, def.Name)
		if err != nil && !errors.Is(err, tarp.ErrNotFound) {
			return err
		}
		if err := reclaimIncompleteIndex(ctx, db, &m); err != nil {
			return err
		}
		m.Definition = def
		m.Version = indexManifestVersion
		return buildIndex(ctx, db, m)
	})
}

func (o Options) ListIndexes(ctx context.Context, dir string) (definitions []document.IndexDefinition, err error) {
	err = o.withOfflineIndexDB(ctx, dir, func(db *tarp.DB) error {
		catalog, err := readIndexCatalog(ctx, db)
		if err != nil {
			return err
		}
		definitions = catalog.definitions()
		return nil
	})
	return definitions, err
}

func (o Options) RebuildIndex(ctx context.Context, dir, collection, name string) error {
	return o.editIndex(ctx, dir, collection, name, func(db *tarp.DB, m indexManifest) error {
		if m.Ready == (indexGeneration{}) {
			return fmt.Errorf("index %q: %w", name, document.ErrIndexNotReady)
		}
		if err := reclaimIncompleteIndex(ctx, db, &m); err != nil {
			return err
		}
		return buildIndex(ctx, db, m)
	})
}

func (o Options) DropIndex(ctx context.Context, dir, collection, name string) error {
	return o.editIndex(ctx, dir, collection, name, func(db *tarp.DB, m indexManifest) error {
		if err := reclaimIncompleteIndex(ctx, db, &m); err != nil {
			return err
		}
		if m.Ready == (indexGeneration{}) {
			return nil
		}
		m.Retired, m.Ready = m.Ready, indexGeneration{}
		if err := writeIndexManifest(ctx, db, m); err != nil {
			return err
		}
		return reclaimIncompleteIndex(ctx, db, &m)
	})
}

func (o Options) withOfflineIndexDB(ctx context.Context, dir string, f func(*tarp.DB) error) (err error) {
	db, err := tarp.OpenExisting(ctx, dir, o.tarpOptions())
	if err != nil {
		return fmt.Errorf("open database for index maintenance: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	return f(db)
}

func (o Options) editIndex(ctx context.Context, dir, collection, name string, f func(*tarp.DB, indexManifest) error) error {
	if err := document.ValidateIndexName(collection, name); err != nil {
		return err
	}
	return o.withOfflineIndexDB(ctx, dir, func(db *tarp.DB) error {
		if _, err := readIndexCatalog(ctx, db); err != nil {
			return err
		}
		m, err := readIndexManifest(ctx, db, collection, name)
		if errors.Is(err, tarp.ErrNotFound) {
			return fmt.Errorf("index %q: %w", name, document.ErrIndexNotReady)
		}
		if err != nil {
			return err
		}
		return f(db, m)
	})
}

func readIndexManifest(ctx context.Context, db *tarp.DB, collection, name string) (indexManifest, error) {
	key := indexMetadataKey(collection, name)
	value, err := db.GetContext(ctx, key)
	if err != nil {
		return indexManifest{}, err
	}
	return decodeIndexManifest(key, value)
}

func writeIndexManifest(ctx context.Context, db *tarp.DB, m indexManifest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := indexMetadataKey(m.Definition.Collection, m.Definition.Name)
	if m.Ready == (indexGeneration{}) && m.Pending == (indexGeneration{}) && m.Retired == (indexGeneration{}) {
		return db.Delete(key)
	}
	// The manifest consists of bounded, validated fields and byte arrays.
	record, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return db.Put(key, record)
}

func buildIndex(ctx context.Context, db *tarp.DB, m indexManifest) error {
	rand.Read(m.Pending[:])
	if err := writeIndexManifest(ctx, db, m); err != nil {
		return fmt.Errorf("record index build: %w", err)
	}
	if err := backfillIndex(ctx, db, m.index(m.Pending)); err != nil {
		return fmt.Errorf("build index %q: %w", m.Definition.Name, err)
	}
	m.Retired, m.Ready, m.Pending = m.Ready, m.Pending, indexGeneration{}
	if err := writeIndexManifest(ctx, db, m); err != nil {
		return fmt.Errorf("publish index %q: %w", m.Definition.Name, err)
	}
	if err := reclaimIncompleteIndex(ctx, db, &m); err != nil {
		return fmt.Errorf("index %q is ready, but previous generation cleanup failed: %w", m.Definition.Name, err)
	}
	return nil
}

// Backfill reads one bounded page at a time. The exclusive database lease
// prevents document changes and each iterator releases its snapshot before writes.
func backfillIndex(ctx context.Context, db *tarp.DB, idx readyIndex) error {
	prefix := collectionPrefix(idx.definition.Collection)
	lower, upper := tarp.PrefixRange(prefix)
	for {
		var batch tarp.WriteBatch
		var last []byte
		count := 0
		for entry, err := range db.ScanRange(ctx, lower, upper) {
			if err != nil {
				return err
			}
			id := string(entry.Key[len(prefix):])
			key := document.Key{Collection: idx.definition.Collection, ID: id}
			if !key.Valid() {
				return errors.New("invalid stored document key")
			}
			doc, err := decode(key, entry.Value)
			if err != nil {
				return err
			}
			obj, err := indexObject(doc.Body)
			if err != nil {
				return err
			}
			entryKey, err := idx.entryKey(obj, id)
			if err != nil {
				return err
			}
			if len(entryKey) != 0 {
				batch.Put(entryKey, nil)
			}
			last = entry.Key
			count++
			if count == indexBatchSize {
				break
			}
		}
		if err := applyIndexBatch(ctx, db, &batch); err != nil {
			return err
		}
		if count < indexBatchSize {
			return nil
		}
		lower = append(last, 0)
	}
}

func reclaimIncompleteIndex(ctx context.Context, db *tarp.DB, m *indexManifest) error {
	zero := indexGeneration{}
	unpublished := m.Pending
	if unpublished == zero {
		unpublished = m.Retired
	}
	if unpublished == zero {
		return nil
	}
	idx := m.index(unpublished)
	if err := reclaimIndexEntries(ctx, db, idx); err != nil {
		return err
	}
	m.Pending, m.Retired = zero, zero
	return writeIndexManifest(ctx, db, *m)
}

func reclaimIndexEntries(ctx context.Context, db *tarp.DB, idx readyIndex) error {
	lower, upper := tarp.PrefixRange(idx.prefix())
	for {
		var batch tarp.WriteBatch
		for key, err := range db.KeysRange(ctx, lower, upper) {
			if err != nil {
				return err
			}
			batch.Delete(key)
			if batch.Len() == indexBatchSize {
				break
			}
		}
		if batch.Len() == 0 {
			return nil
		}
		if err := applyIndexBatch(ctx, db, &batch); err != nil {
			return err
		}
	}
}

func applyIndexBatch(ctx context.Context, db *tarp.DB, batch *tarp.WriteBatch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if batch.Len() == 0 {
		return nil
	}
	return db.Apply(batch)
}
