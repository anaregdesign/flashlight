package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func main() {
	command.Background(func(ctx context.Context, m *operations.Metrics) error {
		db, sub, err := config.LoadWorker(os.LookupEnv)
		if err != nil {
			return err
		}
		return command.WithProjection(ctx, db, m, func(space *hitch.Keyspace, store *hitchstore.Store) error {
			if sub.Principal != "" {
				return management.Supervise(ctx, space, store, hitch.Worker{Principal: sub.Principal, Consumer: sub.Consumer}, m)
			}
			return store.RunProjection(ctx, sub.Subscription)
		})
	})
}
