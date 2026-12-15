package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/management"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func main() {
	command.Main(func(ctx context.Context) error {
		db, sub, err := config.LoadWorker(os.LookupEnv)
		if err != nil {
			return err
		}
		client, space, err := command.OpenHitch(db)
		if err != nil {
			return err
		}
		defer client.Close()
		store, err := hitchstore.Open(ctx, space, nil)
		if err != nil {
			return err
		}
		if sub.Principal != "" {
			return management.Supervise(ctx, space, store, hitch.Worker{Principal: sub.Principal, Consumer: sub.Consumer})
		}
		return store.RunProjection(ctx, sub.Subscription)
	})
}
