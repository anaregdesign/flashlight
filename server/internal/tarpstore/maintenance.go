package tarpstore

import (
	"context"
	"fmt"
	"os"

	"github.com/anaregdesign/tarp"
)

// MinTargetSegmentBytes leaves space for a complete Flashlight atomic write in
// one Tarp DATA segment. Thirty-two maximum-size rewritten documents, their
// keys and record headers, and the old and new entries for eight ready indexes
// plus one unpublished rebuild use less than 13 MiB, including the timestamp
// high-water record and segment header.
const MinTargetSegmentBytes = 16 << 20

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

func destinationError(err error) error {
	// A source health error can wrap an earlier uncertain operation. Tarp
	// reports this call's own publication outcome as a top-level OpError.
	if op, ok := err.(*tarp.OpError); ok && op.Outcome == tarp.Unknown {
		return fmt.Errorf("inspect the destination before retrying uncertain publication: %w", err)
	}
	return err
}
