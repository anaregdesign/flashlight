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
	database, err := config.LoadDatabase(lookup)
	if err != nil {
		return err
	}
	return database.Options.Initialize(ctx, database.DataDir)
}
