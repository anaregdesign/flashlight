package main

import (
	"context"
	"encoding/json"
	"io"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return run(ctx, os.LookupEnv, os.Stdout)
	})
}

func run(ctx context.Context, lookup config.Lookup, output io.Writer) error {
	database, err := config.LoadDatabase(lookup)
	if err != nil {
		return err
	}
	definitions, err := database.Options.ListIndexes(ctx, database.DataDir)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(definitions)
}
