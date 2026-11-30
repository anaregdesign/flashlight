package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func runMaintenance(ctx context.Context, command string, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("flashlight "+command, flag.ContinueOnError)
	var dataDir string
	if command != "verify-backup" {
		flags.StringVar(&dataDir, "data", "", "Path to the database directory (required)")
	}
	var backupDir string
	needsBackup := command == "backup" || command == "verify-backup" || command == "restore"
	if needsBackup {
		flags.StringVar(&backupDir, "backup", "", "Path to the backup directory (required)")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument to %s: %q", command, flags.Arg(0))
	}
	if command != "verify-backup" && dataDir == "" {
		return errors.New("provide the database directory with -data")
	}
	if needsBackup && backupDir == "" {
		return errors.New("provide the backup directory with -backup")
	}

	switch command {
	case "init":
		if err := os.Mkdir(dataDir, 0700); err != nil {
			return fmt.Errorf("create database directory: %w", err)
		}
		store, err := tarpstore.Open(ctx, dataDir)
		if err != nil {
			return fmt.Errorf("initialize database: %w", err)
		}
		return store.Close()
	case "backup":
		return tarpstore.Backup(ctx, dataDir, backupDir)
	case "verify-backup":
		info, err := tarpstore.VerifyBackup(ctx, backupDir)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "verified backup at sequence %d with %d live keys\n", info.LastUserSequence, info.LiveKeys)
		return err
	case "restore":
		return tarpstore.Restore(ctx, backupDir, dataDir)
	case "compact":
		result, err := tarpstore.Compact(ctx, dataDir)
		if err != nil && result.UnlinkedBytes == 0 && result.PinnedRetiredDataBytes == 0 {
			return err
		}
		_, outputErr := fmt.Fprintf(output, "compaction unlinked %d bytes; %d retired DATA bytes remain pinned\n", result.UnlinkedBytes, result.PinnedRetiredDataBytes)
		return errors.Join(err, outputErr)
	default:
		return fmt.Errorf("unknown maintenance command %q", command)
	}
}
