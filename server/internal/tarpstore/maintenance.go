package tarpstore

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/anaregdesign/tarp"
)

func databaseOptions() tarp.Options {
	return tarp.Options{IndexMode: tarp.IndexBTree}
}

// Initialize creates a database in a new directory under an existing parent.
func Initialize(ctx context.Context, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}
	db, err := tarp.OpenContext(ctx, dir, databaseOptions())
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

func Backup(ctx context.Context, dataDir, backupDir string) (err error) {
	db, err := tarp.OpenExisting(ctx, dataDir, databaseOptions())
	if err != nil {
		return fmt.Errorf("open database for backup: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	return destinationError(db.Backup(ctx, backupDir))
}

func VerifyBackup(ctx context.Context, backupDir string) (tarp.BackupInfo, error) {
	return tarp.VerifyBackup(ctx, backupDir)
}

func Restore(ctx context.Context, backupDir, dataDir string) error {
	options := databaseOptions()
	if err := tarp.Restore(ctx, tarp.RestoreRequest{
		Source:      backupDir,
		Destination: dataDir,
		Limits:      options.RestoreLimits(),
	}); err != nil {
		return destinationError(err)
	}

	store, err := OpenExistingWithObserver(ctx, dataDir, nil)
	if err != nil {
		return fmt.Errorf("restored database was published but could not be reopened: %w", err)
	}
	if err := store.Close(); err != nil {
		return fmt.Errorf("restored database was reopened but could not be closed cleanly: %w", err)
	}
	return nil
}

// Compact builds a full checkpoint while no server holds the database lease.
func Compact(ctx context.Context, dataDir string) (result tarp.CompactResult, err error) {
	db, err := tarp.OpenExisting(ctx, dataDir, databaseOptions())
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
