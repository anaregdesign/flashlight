package tarpstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/anaregdesign/tarp"
)

func databaseOptions() tarp.Options {
	return tarp.Options{IndexMode: tarp.IndexBTree}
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

	db, err := tarp.OpenExisting(ctx, dataDir, options)
	if err != nil {
		return fmt.Errorf("restored database was published but could not be reopened: %w", err)
	}
	if err := db.Close(); err != nil {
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
	var op *tarp.OpError
	if errors.As(err, &op) && op.Outcome == tarp.Unknown {
		return fmt.Errorf("inspect the destination before retrying uncertain publication: %w", err)
	}
	return err
}
