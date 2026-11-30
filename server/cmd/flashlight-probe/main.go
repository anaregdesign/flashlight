package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

func main() {
	command.Main(func(ctx context.Context) error {
		settings, err := config.LoadProbe(os.LookupEnv)
		if err != nil {
			return err
		}
		return httpserver.ProbeReadiness(ctx, settings)
	})
}
