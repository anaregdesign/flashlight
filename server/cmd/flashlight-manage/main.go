package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/management"
)

func main() {
	command.Main(func(ctx context.Context) error {
		settings, err := config.LoadManagement(os.LookupEnv)
		if err != nil {
			return err
		}
		admin, err := command.OpenAdmin(settings.Database)
		if err != nil {
			return err
		}
		defer admin.Close()
		return management.Manage(ctx, settings, admin)
	})
}
