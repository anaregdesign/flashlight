package main

import (
	"context"
	"os"

	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/hosting"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func main() {
	command.Background(func(ctx context.Context, m *operations.Metrics) error {
		cfg, err := hosting.LoadProjection(os.LookupEnv)
		if err != nil {
			return err
		}
		worker, err := hosting.OpenProjection(ctx, config.WithWorkerMetrics(cfg, m))
		if err != nil {
			return err
		}
		defer worker.Close()
		return worker.RunWorkers(ctx)
	})
}
