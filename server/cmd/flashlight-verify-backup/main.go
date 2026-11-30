package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return run(ctx, os.LookupEnv, os.Stdout)
	})
}

func run(ctx context.Context, lookup config.Lookup, output io.Writer) error {
	dir, err := config.LoadBackupDir(lookup)
	if err != nil {
		return err
	}
	info, err := tarpstore.VerifyBackup(ctx, dir)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "verified backup at sequence %d with %d live keys\n", info.LastUserSequence, info.LiveKeys)
	return err
}
