package tarpstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"

	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

var _ admin.Backend = (*Store)(nil)

type filesystemSpace struct {
	available uint64
	id        filesystemID
}

// AdminStatus reports the current storage handle state and cleaner activity.
func (s *Store) AdminStatus() admin.StorageStatus {
	stats, cleaner := s.Stats(), s.AutoCompactionStatus()
	available := cleaner.AvailableBytes
	if space, err := readFilesystemSpace(s.dir); err == nil {
		available = space.available
	}
	return admin.StorageStatus{
		Fenced:                   s.Fenced(),
		SelectedDataBytes:        stats.SelectedDataBytes,
		AvailableBytes:           available,
		WriteReserveBytes:        cleaner.WriteReserveBytes,
		PendingReclaimDataBytes:  cleaner.PendingReclaimDataBytes,
		PinnedRetiredDataBytes:   uint64(max(0, cleaner.PinnedRetiredDataBytes)),
		CompactionDeferredReason: cleaner.DeferredReason,
		CompactionFailed:         cleaner.LastError != nil,
	}
}

// AdminListIndexes copies up to limit ready definitions ordered by collection
// and name. The cursor is exclusive. An empty collection includes all collections.
func (s *Store) AdminListIndexes(collection, afterCollection, afterName string, limit int) []document.IndexDefinition {
	if limit <= 0 {
		return nil
	}
	start := sort.Search(len(s.indexDefinitions), func(i int) bool {
		definition := s.indexDefinitions[i]
		if definition.Collection < collection {
			return false
		}
		if definition.Collection != afterCollection {
			return definition.Collection > afterCollection
		}
		return definition.Name > afterName
	})
	window := s.indexDefinitions[start:]
	definitions := make([]document.IndexDefinition, 0, min(len(window), limit))
	for _, definition := range window[:min(len(window), limit)] {
		if collection != "" && definition.Collection != collection {
			break
		}
		definition.Fields = slices.Clone(definition.Fields)
		for i := range definition.Fields {
			definition.Fields[i].Path = slices.Clone(definition.Fields[i].Path)
		}
		definitions = append(definitions, definition)
	}
	return definitions
}

// Backup takes a consistent cut of the open database while writes continue.
func (s *Store) Backup(ctx context.Context, destination string) error {
	if s.Fenced() {
		return admin.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := readFilesystemSpace(s.dir)
	if err != nil {
		return fmt.Errorf("sample backup source headroom: %w", err)
	}
	reserve := s.AutoCompactionStatus().WriteReserveBytes
	if source.available <= reserve {
		return fmt.Errorf("backup source headroom: %w", admin.ErrInsufficientSpace)
	}
	archive, err := readFilesystemSpace(filepath.Dir(destination))
	if err != nil {
		return fmt.Errorf("sample archive headroom: %w", err)
	}
	available := archive.available
	if source.id == archive.id {
		available = min(available, source.available)
		available -= min(available, reserve)
	}
	if available < s.Stats().SelectedDataBytes {
		// This is a lower bound. PARITY, metadata, verification scratch,
		// filesystem quotas, and concurrent writes can require more space.
		return fmt.Errorf("backup archive headroom: %w", admin.ErrInsufficientSpace)
	}
	return s.adminMaintenanceError("backup", false, s.db.Backup(ctx, destination))
}

// VerifyBackup checks an immutable archive and places sort scratch beside it.
func (s *Store) VerifyBackup(ctx context.Context, source string) (admin.BackupInfo, error) {
	info, err := tarp.VerifyBackupWithScratch(ctx, source, filepath.Dir(source))
	if errors.Is(err, tarp.ErrNoSpace) {
		err = errors.Join(admin.ErrInsufficientSpace, err)
	}
	return admin.BackupInfo{Sequence: info.LastUserSequence, LiveKeys: info.LiveKeys}, err
}

// Compact builds a key-ordered checkpoint through the existing live handle.
func (s *Store) Compact(ctx context.Context) (admin.CompactionResult, error) {
	if s.Fenced() {
		return admin.CompactionResult{}, admin.ErrUnavailable
	}
	estimate, err := s.db.EstimateKeyOrderCompaction(ctx)
	if err != nil {
		return admin.CompactionResult{}, s.adminMaintenanceError("estimate-key-order-compaction", false, err)
	}
	space, err := readFilesystemSpace(s.dir)
	if err != nil {
		return admin.CompactionResult{}, fmt.Errorf("sample compaction headroom: %w", err)
	}
	reserve := s.AutoCompactionStatus().WriteReserveBytes
	if space.available < reserve || space.available-reserve < estimate.RewriteRecordBytesUpperBound {
		return admin.CompactionResult{}, fmt.Errorf("compaction headroom: %w", admin.ErrInsufficientSpace)
	}
	// The estimate is advisory. Tarp checks current staging capacity and
	// preserves writer headroom when it builds the ordered checkpoint.
	result, err := s.db.Compact(ctx, tarp.WithKeyOrder())
	return admin.CompactionResult{
		UnlinkedBytes:          result.UnlinkedBytes,
		PinnedRetiredDataBytes: result.PinnedRetiredDataBytes,
	}, s.adminMaintenanceError("compact", true, err)
}

func (s *Store) adminMaintenanceError(operation string, changesDatabase bool, err error) error {
	if err == nil {
		return nil
	}
	// An unhealthy admission error can wrap a prior operation. A direct
	// OpError describes this call, even when its cause includes ErrUnhealthy.
	op, ok := err.(*tarp.OpError)
	unhealthy := errors.Is(err, tarp.ErrUnhealthy)
	if !ok && !unhealthy {
		ok = errors.As(err, &op)
	}
	outcome := tarp.NotApplied
	if ok && op.Operation == operation {
		outcome = op.Outcome
	}
	unsafePublication := changesDatabase && outcome == tarp.Unknown
	if !unhealthy && !unsafePublication {
		// Backup and checkpoint source errors can poison the handle before
		// returning their underlying cause. Probe admission without writing.
		snapshot, healthErr := s.db.Snapshot()
		if healthErr == nil {
			snapshot.Close()
		}
		unhealthy = errors.Is(healthErr, tarp.ErrUnhealthy)
	}
	if unhealthy || unsafePublication {
		s.fence()
	}
	switch {
	case outcome == tarp.Unknown:
		return errors.Join(admin.ErrUncertain, err)
	case outcome == tarp.Committed:
		return errors.Join(admin.ErrCommitted, err)
	case unhealthy, errors.Is(err, tarp.ErrClosed):
		return errors.Join(admin.ErrUnavailable, err)
	case errors.Is(err, tarp.ErrNoSpace):
		return errors.Join(admin.ErrInsufficientSpace, err)
	case errors.Is(err, tarp.ErrBusy):
		return errors.Join(admin.ErrBusy, err)
	default:
		return err
	}
}
