package main

import (
	"context"
	"errors"
	"os"

	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/hosting"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/health"
)

func main() {
	command.Background(func(ctx context.Context, m *operations.Metrics) (result error) {
		addr, err := config.LoadHealthAddress(os.LookupEnv)
		if err != nil {
			return err
		}
		cfg, err := hosting.LoadProjection(os.LookupEnv)
		if err != nil {
			return err
		}
		worker, err := hosting.OpenProjection(ctx, config.WithWorkerMetrics(cfg, m))
		if err != nil {
			return err
		}
		defer func() { result = errors.Join(result, worker.Close()) }()
		pool, err := workerpool.New(workerpool.DefaultLimits())
		if err != nil {
			return err
		}
		if err = worker.RegisterWorkers(pool); err != nil {
			return err
		}
		return health.Run(ctx, addr, health.Config{Active: pool.Ready}, pool.Run)
	})
}
