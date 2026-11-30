package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/anaregdesign/flashlight/server/internal/config"
)

func runIndexMaintenance(ctx context.Context, operation config.Operation, lookup config.Lookup, output io.Writer) error {
	database, err := config.LoadDatabase(lookup)
	if err != nil {
		return err
	}
	if operation == config.OperationIndexList {
		definitions, err := database.Options.ListIndexes(ctx, database.DataDir)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(definitions)
	}
	definition, err := config.LoadIndex(lookup, operation == config.OperationIndexCreate)
	if err != nil {
		return err
	}

	switch operation {
	case config.OperationIndexCreate:
		return database.Options.CreateIndex(ctx, database.DataDir, definition)
	case config.OperationIndexRebuild:
		return database.Options.RebuildIndex(ctx, database.DataDir, definition.Collection, definition.Name)
	case config.OperationIndexDrop:
		return database.Options.DropIndex(ctx, database.DataDir, definition.Collection, definition.Name)
	default:
		return fmt.Errorf("unknown index operation %q", operation)
	}
}
