package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/anaregdesign/flashlight/server/internal/config"
)

func runIndexMaintenance(ctx context.Context, command string, lookup config.Lookup, output io.Writer) error {
	switch command {
	case "create", "list", "rebuild", "drop":
	default:
		return errors.New("use flashlight index create|list|rebuild|drop")
	}
	database, err := config.LoadDatabase(lookup)
	if err != nil {
		return err
	}
	if command == "list" {
		definitions, err := database.Options.ListIndexes(ctx, database.DataDir)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(definitions)
	}
	definition, err := config.LoadIndex(lookup, command == "create")
	if err != nil {
		return err
	}

	switch command {
	case "create":
		return database.Options.CreateIndex(ctx, database.DataDir, definition)
	case "rebuild":
		return database.Options.RebuildIndex(ctx, database.DataDir, definition.Collection, definition.Name)
	default:
		return database.Options.DropIndex(ctx, database.DataDir, definition.Collection, definition.Name)
	}
}
