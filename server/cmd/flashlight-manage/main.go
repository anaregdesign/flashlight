package main

import (
	"context"
	"os"
	"sync/atomic"

	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/health"
)

func main() {
	command.Background(func(ctx context.Context, m *operations.Metrics) error {
		settings, err := config.LoadManagement(os.LookupEnv)
		if err != nil {
			return err
		}
		admin, err := command.OpenAdmin(settings.Namespace)
		if err != nil {
			return err
		}
		defer admin.Close()
		var active atomic.Bool
		return health.Run(ctx, settings.HealthAddress, health.Config{Active: active.Load}, func(ctx context.Context) error {
			active.Store(true)
			defer active.Store(false)
			return management.Manage(ctx, settings.Config, admin, m)
		})
	})
}
