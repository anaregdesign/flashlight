package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/management"
	"github.com/anaregdesign/flashlight/server/internal/operations"
)

func main() {
	command.Background(func(ctx context.Context, m *operations.Metrics) error {
		settings, err := config.LoadManagement(os.LookupEnv)
		if err != nil {
			return err
		}
		admin, err := command.OpenAdmin(settings.Database)
		if err != nil {
			return err
		}
		defer admin.Close()
		return management.Manage(ctx, settings, admin, m)
	})
}
