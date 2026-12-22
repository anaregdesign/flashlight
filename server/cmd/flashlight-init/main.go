package main

import (
	"context"
	"fmt"
	"os"

	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return run(ctx, os.LookupEnv)
	})
}

func run(ctx context.Context, lookup config.Lookup) error {
	namespace, indexes, feed, ttl, err := config.LoadInitializer(lookup)
	if err != nil {
		return err
	}
	client, space, err := command.OpenHitch(namespace)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := hitchstore.Initialize(ctx, space, indexes, feed, ttl...); err != nil {
		return fmt.Errorf("initialize Flashlight keyspace: %w", err)
	}
	return nil
}
