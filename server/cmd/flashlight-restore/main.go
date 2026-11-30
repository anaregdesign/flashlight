package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return run(ctx, os.LookupEnv)
	})
}

func run(ctx context.Context, lookup config.Lookup) error {
	settings, err := config.LoadRestore(lookup)
	if err != nil {
		return err
	}
	return settings.Database.Options.Restore(ctx, settings.BackupDir, settings.Database.DataDir)
}
