package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func runMaintenance(ctx context.Context, command string, lookup config.Lookup, output io.Writer) error {
	var database config.Database
	var err error
	if command != "verify-backup" {
		database, err = config.LoadDatabase(lookup)
		if err != nil {
			return err
		}
	}
	var backupDir string
	if command == "backup" || command == "verify-backup" || command == "restore" {
		backupDir, err = config.LoadBackupDir(lookup)
		if err != nil {
			return err
		}
	}

	switch command {
	case "init":
		return database.Options.Initialize(ctx, database.DataDir)
	case "backup":
		return database.Options.Backup(ctx, database.DataDir, backupDir)
	case "verify-backup":
		info, err := tarpstore.VerifyBackup(ctx, backupDir)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "verified backup at sequence %d with %d live keys\n", info.LastUserSequence, info.LiveKeys)
		return err
	case "restore":
		return database.Options.Restore(ctx, backupDir, database.DataDir)
	case "compact":
		result, err := database.Options.Compact(ctx, database.DataDir)
		if err != nil && result.UnlinkedBytes == 0 && result.PinnedRetiredDataBytes == 0 {
			return err
		}
		_, outputErr := fmt.Fprintf(output, "compaction unlinked %d bytes; %d retired DATA bytes remain pinned\n", result.UnlinkedBytes, result.PinnedRetiredDataBytes)
		return errors.Join(err, outputErr)
	default:
		return fmt.Errorf("unknown maintenance command %q", command)
	}
}
