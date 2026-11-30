package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

const indexUsage = `Usage: flashlight index create -data DB -collection COLLECTION -name INDEX -fields JSON
       flashlight index list -data DB
       flashlight index rebuild -data DB -collection COLLECTION -name INDEX
       flashlight index drop -data DB -collection COLLECTION -name INDEX`

func runIndexMaintenance(ctx context.Context, args []string, output io.Writer) error {
	if len(args) == 0 {
		return errors.New(indexUsage)
	}
	command := args[0]
	switch command {
	case "-h", "--help", "-help":
		_, err := fmt.Fprintln(output, indexUsage)
		return err
	case "create", "list", "rebuild", "drop":
	default:
		return fmt.Errorf("unknown index command %q", command)
	}
	flags := flag.NewFlagSet("flashlight index "+command, flag.ContinueOnError)
	flags.SetOutput(output)
	flags.Usage = func() {
		fmt.Fprintln(output, indexUsage)
		flags.PrintDefaults()
	}
	data := flags.String("data", "", "Path to the existing database directory")
	var def document.IndexDefinition
	var fields string
	if command != "list" {
		flags.StringVar(&def.Collection, "collection", "", "Collection name")
		flags.StringVar(&def.Name, "name", "", "Index name")
	}
	if command == "create" {
		flags.StringVar(&fields, "fields", "", `Ordered field descriptors, for example [{"path":["status"],"type":"string"}]`)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *data == "" || flags.NArg() != 0 {
		return errors.New("provide the database directory with -data")
	}

	switch command {
	case "create":
		decoder := json.NewDecoder(strings.NewReader(fields))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&def.Fields); err != nil {
			return fmt.Errorf("read index field descriptors: %w", err)
		}
		if _, err := decoder.Token(); err != io.EOF {
			return errors.New("unexpected data after index field descriptors")
		}
		return tarpstore.CreateIndex(ctx, *data, def)
	case "list":
		definitions, err := tarpstore.ListIndexes(ctx, *data)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(definitions)
	case "rebuild":
		return tarpstore.RebuildIndex(ctx, *data, def.Collection, def.Name)
	default:
		return tarpstore.DropIndex(ctx, *data, def.Collection, def.Name)
	}
}
