package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func runMaintenance(ctx context.Context, operation config.Operation, lookup config.Lookup, output io.Writer) error {
	var database config.Database
	var err error
	if operation != config.OperationVerifyBackup {
		database, err = config.LoadDatabase(lookup)
		if err != nil {
			return err
		}
	}
	var backupDir string
	if operation == config.OperationBackup || operation == config.OperationVerifyBackup || operation == config.OperationRestore {
		backupDir, err = config.LoadBackupDir(lookup)
		if err != nil {
			return err
		}
	}

	switch operation {
	case config.OperationInit:
		return database.Options.Initialize(ctx, database.DataDir)
	case config.OperationBackup:
		return database.Options.Backup(ctx, database.DataDir, backupDir)
	case config.OperationVerifyBackup:
		info, err := tarpstore.VerifyBackup(ctx, backupDir)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "verified backup at sequence %d with %d live keys\n", info.LastUserSequence, info.LiveKeys)
		return err
	case config.OperationRestore:
		return database.Options.Restore(ctx, backupDir, database.DataDir)
	case config.OperationCompact:
		result, err := database.Options.Compact(ctx, database.DataDir)
		if err != nil && result.UnlinkedBytes == 0 && result.PinnedRetiredDataBytes == 0 {
			return err
		}
		_, outputErr := fmt.Fprintf(output, "compaction unlinked %d bytes; %d retired DATA bytes remain pinned\n", result.UnlinkedBytes, result.PinnedRetiredDataBytes)
		return errors.Join(err, outputErr)
	default:
		return fmt.Errorf("unknown maintenance operation %q", operation)
	}
}
