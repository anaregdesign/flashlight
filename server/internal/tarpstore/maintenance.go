package tarpstore

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/anaregdesign/tarp"
)

// Options configures the Tarp resources used by one database operation.
// Zero fields use Tarp's defaults.
type Options struct {
	BTreeMemoryBudgetBytes int64
	ValueCacheBudgetBytes  int64
	TargetSegmentBytes     int64
	ReadFileHandles        int
}

func (o Options) tarpOptions() tarp.Options {
	return tarp.Options{
		IndexMode:              tarp.IndexBTree,
		BTreeMemoryBudgetBytes: o.BTreeMemoryBudgetBytes,
		ValueCacheBudgetBytes:  o.ValueCacheBudgetBytes,
		TargetSegmentBytes:     o.TargetSegmentBytes,
		ReadFileHandles:        o.ReadFileHandles,
	}
}

// Initialize creates a database in a new directory under an existing parent.
func (o Options) Initialize(ctx context.Context, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}
	db, err := tarp.OpenContext(ctx, dir, o.tarpOptions())
	if err != nil {
		// Preserve the newly created directory for inspection if initialization
		// fails after Tarp starts writing its files.
		return fmt.Errorf("initialize database: %w", err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("close initialized database: %w", err)
	}
	return nil
}

func (o Options) Backup(ctx context.Context, dataDir, backupDir string) (err error) {
	db, err := tarp.OpenExisting(ctx, dataDir, o.tarpOptions())
	if err != nil {
		return fmt.Errorf("open database for backup: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	return destinationError(db.Backup(ctx, backupDir))
}

func VerifyBackup(ctx context.Context, backupDir string) (tarp.BackupInfo, error) {
	return tarp.VerifyBackup(ctx, backupDir)
}

func (o Options) Restore(ctx context.Context, backupDir, dataDir string) error {
	if err := tarp.Restore(ctx, tarp.RestoreRequest{
		Source:      backupDir,
		Destination: dataDir,
		Limits:      o.tarpOptions().RestoreLimits(),
	}); err != nil {
		return destinationError(err)
	}

	store, err := o.OpenExistingWithObserver(ctx, dataDir, nil)
	if err != nil {
		return fmt.Errorf("restored database was published but could not be reopened: %w", err)
	}
	if err := store.Close(); err != nil {
		return fmt.Errorf("restored database was reopened but could not be closed cleanly: %w", err)
	}
	return nil
}

// Compact builds a full checkpoint while no server holds the database lease.
func (o Options) Compact(ctx context.Context, dataDir string) (result tarp.CompactResult, err error) {
	db, err := tarp.OpenExisting(ctx, dataDir, o.tarpOptions())
	if err != nil {
		return result, fmt.Errorf("open database for compaction: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	return db.Compact(ctx)
}

func destinationError(err error) error {
	// A source health error can wrap an earlier uncertain operation. Tarp
	// reports this call's own publication outcome as a top-level OpError.
	if op, ok := err.(*tarp.OpError); ok && op.Outcome == tarp.Unknown {
		return fmt.Errorf("inspect the destination before retrying uncertain publication: %w", err)
	}
	return err
}
