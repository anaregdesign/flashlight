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
	"time"

	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
	"google.golang.org/protobuf/proto"
)

const (
	indexManifestVersion = 1
	indexBatchSize       = 256
	indexBackfillBytes   = 4 << 20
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
	slices.SortFunc(definitions, compareIndexDefinitions)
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

// ListIndexes reads ready definitions from a database whose server is stopped.
func (o Options) ListIndexes(ctx context.Context, dir string) (definitions []document.IndexDefinition, err error) {
	db, err := tarp.OpenExisting(ctx, dir, o.tarpOptions())
	if err != nil {
		return nil, fmt.Errorf("open database for index inspection: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	catalog, err := readIndexCatalog(ctx, db)
	if err != nil {
		return nil, err
	}
	return catalog.definitions(), nil
}

func compareIndexDefinitions(a, b document.IndexDefinition) int {
	if compared := cmp.Compare(a.Collection, b.Collection); compared != 0 {
		return compared
	}
	return cmp.Compare(a.Name, b.Name)
}

func cloneIndexDefinition(def document.IndexDefinition) document.IndexDefinition {
	def.Fields = slices.Clone(def.Fields)
	for i := range def.Fields {
		def.Fields[i].Path = slices.Clone(def.Fields[i].Path)
	}
	return def
}

func readIndexManifest(ctx context.Context, db *tarp.DB, collection, name string) (indexManifest, error) {
	key := indexMetadataKey(collection, name)
	value, err := db.GetContext(ctx, key)
	if err != nil {
		return indexManifest{}, err
	}
	return decodeIndexManifest(key, value)
}

type indexBuild struct {
	index readyIndex
	err   error
}

func (s *Store) CreateIndex(ctx context.Context, def document.IndexDefinition) error {
	if err := def.ValidateForCreation(); err != nil {
		return err
	}
	if !s.indexJob.TryLock() {
		return admin.ErrBusy
	}
	defer s.indexJob.Unlock()
	if s.Fenced() {
		return admin.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := s.indexes.find(def.Collection, def.Name); exists {
		return admin.ErrIndexExists
	}
	if len(s.indexes[def.Collection]) >= document.MaxIndexes {
		return admin.ErrIndexLimit
	}
	m, err := s.loadIndexManifest(ctx, def.Collection, def.Name)
	if err != nil && !errors.Is(err, admin.ErrIndexNotFound) {
		return err
	}
	if err := s.reclaimIncompleteIndex(ctx, &m); err != nil {
		return err
	}
	m.Definition = cloneIndexDefinition(def)
	m.Version = indexManifestVersion
	return s.buildIndex(ctx, m)
}

func (s *Store) RebuildIndex(ctx context.Context, collection, name string) error {
	if !s.indexJob.TryLock() {
		return admin.ErrBusy
	}
	defer s.indexJob.Unlock()
	m, err := s.loadIndexManifest(ctx, collection, name)
	if err != nil {
		return err
	}
	if m.Ready == (indexGeneration{}) {
		return admin.ErrIndexNotFound
	}
	if err := m.Definition.ValidateForCreation(); err != nil {
		return errors.Join(admin.ErrIndexIncompatible, err)
	}
	if err := s.reclaimIncompleteIndex(ctx, &m); err != nil {
		return err
	}
	return s.buildIndex(ctx, m)
}

func (s *Store) DropIndex(ctx context.Context, collection, name string) error {
	if !s.indexJob.TryLock() {
		return admin.ErrBusy
	}
	defer s.indexJob.Unlock()
	m, err := s.loadIndexManifest(ctx, collection, name)
	if err != nil {
		return err
	}
	if err := s.reclaimIncompleteIndex(ctx, &m); err != nil {
		return err
	}
	if m.Ready == (indexGeneration{}) {
		return nil
	}
	m.Retired, m.Ready = m.Ready, indexGeneration{}
	if err := s.publishIndex(ctx, m); err != nil {
		return fmt.Errorf("drop index: %w", err)
	}
	return s.cleanupPublishedIndex(ctx, &m)
}

func (s *Store) loadIndexManifest(ctx context.Context, collection, name string) (indexManifest, error) {
	if err := document.ValidateIndexName(collection, name); err != nil {
		return indexManifest{}, err
	}
	if s.Fenced() {
		return indexManifest{}, admin.ErrUnavailable
	}
	m, err := readIndexManifest(ctx, s.db, collection, name)
	if errors.Is(err, tarp.ErrNotFound) {
		return indexManifest{}, admin.ErrIndexNotFound
	}
	return m, s.adminMaintenanceError("", false, err)
}

func (s *Store) writeIndexManifest(ctx context.Context, m indexManifest, publishing bool) error {
	var batch tarp.WriteBatch
	key := indexMetadataKey(m.Definition.Collection, m.Definition.Name)
	if m.Ready == (indexGeneration{}) && m.Pending == (indexGeneration{}) && m.Retired == (indexGeneration{}) {
		batch.Delete(key)
	} else {
		record, err := json.Marshal(m)
		if err != nil {
			return err
		}
		batch.Put(key, record)
	}
	return s.commitIndexBatch(ctx, &batch, publishing)
}

func (s *Store) buildIndex(ctx context.Context, m indexManifest) (result error) {
	rand.Read(m.Pending[:])
	pending := &indexBuild{index: m.index(m.Pending)}
	if err := s.beginIndexBuild(ctx, m, pending); err != nil {
		return fmt.Errorf("record index build: %w", err)
	}
	published := false
	defer func() {
		if published {
			return
		}
		// Clear the foreground registration even if the job context was
		// canceled. A later retry will reclaim unpublished on-disk entries.
		s.mutation <- struct{}{}
		s.pendingIndex = nil
		s.releaseMutation()
		if ctx.Err() == nil && !s.Fenced() && !errors.Is(result, admin.ErrUnavailable) {
			result = errors.Join(result, s.reclaimIncompleteIndex(ctx, &m))
		}
	}()

	prefix := collectionPrefix(m.Definition.Collection)
	lower, collectionEnd := tarp.PrefixRange(prefix)
	var upper []byte
	// The pending generation already tracks new documents. Cap the scan at
	// the current high key so increasing IDs cannot prolong it indefinitely.
	for key, err := range s.db.KeysRange(ctx, lower, collectionEnd, tarp.WithReverse()) {
		if err != nil {
			return s.adminMaintenanceError("", false, err)
		}
		upper = append(key, 0)
		break
	}
	if upper == nil {
		lower = nil
	}
	for lower != nil {
		next, err := s.backfillIndexPage(ctx, pending, prefix, lower, upper)
		if err != nil {
			return fmt.Errorf("build index %q: %w", m.Definition.Name, err)
		}
		lower = next
	}
	ready := m
	ready.Retired, ready.Ready, ready.Pending = m.Ready, m.Pending, indexGeneration{}
	if err := s.publishIndex(ctx, ready); err != nil {
		return fmt.Errorf("publish index %q: %w", m.Definition.Name, err)
	}
	published = true
	return s.cleanupPublishedIndex(ctx, &ready)
}

func (s *Store) beginIndexBuild(ctx context.Context, m indexManifest, pending *indexBuild) error {
	if err := s.lockIndexMutation(ctx); err != nil {
		return err
	}
	defer s.releaseMutation()
	if err := s.writeIndexManifest(ctx, m, false); err != nil {
		return err
	}
	s.pendingIndex = pending
	return nil
}

// Backfill holds the foreground mutation gate for one page. Each document
// read here is current until its entry is written. Foreground batches record
// their own pending-generation changes, including keys behind the cursor.
func (s *Store) backfillIndexPage(ctx context.Context, pending *indexBuild, prefix, lower, upper []byte) ([]byte, error) {
	if err := s.lockIndexMutation(ctx); err != nil {
		return nil, err
	}
	started := s.observationStart()
	var count int
	defer func() {
		if s.observer == nil {
			s.releaseMutation()
			return
		}
		elapsed := time.Since(started)
		s.releaseMutation()
		s.observer.ObserveStoragePhase("IndexBuild", "backfill_page", elapsed)
		s.observer.ObserveStorageReadWork("IndexBuild", count)
	}()
	if pending.err != nil {
		return nil, errors.Join(admin.ErrIndexIncompatible, pending.err)
	}

	var batch tarp.WriteBatch
	var next []byte
	var readBytes int
	for entry, err := range s.documents.ScanRange(ctx, lower, upper) {
		if err != nil {
			return nil, s.adminMaintenanceError("", false, err)
		}
		count++
		key := document.Key{Collection: pending.index.definition.Collection, ID: string(entry.Key[len(prefix):])}
		if !key.Valid() {
			return nil, errors.New("invalid stored document key")
		}
		if err := validateDocumentIdentity(key, entry.Value); err != nil {
			return nil, err
		}
		body := &flashlightv1.MapValue{Fields: entry.Value.GetFields()}
		entryKey, err := pending.index.entryKey(body, key.ID)
		if err != nil {
			return nil, errors.Join(admin.ErrIndexIncompatible, err)
		}
		if len(entryKey) != 0 {
			batch.Put(entryKey, nil)
		}
		readBytes += proto.Size(entry.Value)
		// Limit large documents independently of the entry count so writers
		// get a chance to proceed between pages.
		if count == indexBatchSize || readBytes >= indexBackfillBytes {
			next = append(entry.Key, 0)
			break
		}
	}
	if err := s.commitIndexBatch(ctx, &batch, false); err != nil {
		return nil, err
	}
	return next, nil
}

func (s *Store) publishIndex(ctx context.Context, m indexManifest) error {
	if err := s.lockIndexMutation(ctx); err != nil {
		return err
	}
	defer s.releaseMutation()
	if pending := s.pendingIndex; pending != nil && pending.err != nil {
		return errors.Join(admin.ErrIndexIncompatible, pending.err)
	}
	if err := s.writeIndexManifest(ctx, m, true); err != nil {
		return err
	}

	// The old generation is still intact. Query captures its catalog entry
	// and Tarp snapshot together before this swap or sees the new catalog.
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	s.pendingIndex = nil
	indexes := s.indexes[m.Definition.Collection]
	for i, idx := range indexes {
		if idx.definition.Name == m.Definition.Name {
			indexes = slices.Delete(indexes, i, i+1)
			break
		}
	}
	i, exists := slices.BinarySearchFunc(s.indexDefinitions, m.Definition, compareIndexDefinitions)
	if m.Ready == (indexGeneration{}) {
		if exists {
			s.indexDefinitions = slices.Delete(s.indexDefinitions, i, i+1)
		}
	} else {
		indexes = append(indexes, m.index(m.Ready))
		if !exists {
			s.indexDefinitions = slices.Insert(s.indexDefinitions, i, m.Definition)
		}
	}
	if len(indexes) == 0 {
		delete(s.indexes, m.Definition.Collection)
	} else {
		s.indexes[m.Definition.Collection] = indexes
	}
	return nil
}

func (s *Store) cleanupPublishedIndex(ctx context.Context, m *indexManifest) error {
	if err := s.reclaimIncompleteIndex(ctx, m); err != nil {
		return fmt.Errorf("index %q was published but generation cleanup failed: %w", m.Definition.Name, errors.Join(admin.ErrCommitted, err))
	}
	return nil
}

func (s *Store) reclaimIncompleteIndex(ctx context.Context, m *indexManifest) error {
	zero := indexGeneration{}
	unpublished := m.Pending
	if unpublished == zero {
		unpublished = m.Retired
	}
	if unpublished == zero {
		return nil
	}

	lower, upper := tarp.PrefixRange(m.index(unpublished).prefix())
	for {
		var batch tarp.WriteBatch
		for key, err := range s.db.KeysRange(ctx, lower, upper) {
			if err != nil {
				return s.adminMaintenanceError("", false, err)
			}
			batch.Delete(key)
			if batch.Len() == indexBatchSize {
				break
			}
		}
		if batch.Len() == 0 {
			break
		}
		if err := s.commitIndexBatch(ctx, &batch, false); err != nil {
			return err
		}
	}
	m.Pending, m.Retired = zero, zero
	return s.writeIndexManifest(ctx, *m, false)
}

func (s *Store) lockIndexMutation(ctx context.Context) error {
	if err := s.acquireMutation(ctx); errors.Is(err, document.ErrUnavailable) {
		return admin.ErrUnavailable
	} else {
		return err
	}
}

func (s *Store) commitIndexBatch(ctx context.Context, batch *tarp.WriteBatch, publishing bool) error {
	if s.Fenced() {
		return admin.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if batch.Len() == 0 {
		return nil
	}
	err := s.apply(batch)
	mapped := s.adminMaintenanceError("apply", true, err)
	if errors.Is(mapped, admin.ErrCommitted) {
		if publishing {
			// The manifest committed, but the handle could not publish it
			// in memory. Preserve the generation for recovery on reopen.
			s.fence()
			return mapped
		}
		// A durable step in an unpublished generation is distinct from
		// a completed index change.
		if s.Fenced() {
			return errors.Join(admin.ErrUnavailable, err)
		}
		return err
	}
	return mapped
}
