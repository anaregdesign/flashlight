package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func main() {
	command.Background(func(ctx context.Context, m *operations.Metrics) error {
		db, err := config.LoadRebuild(os.LookupEnv)
		if err != nil {
			return err
		}
		opts, err := config.LoadRepair(os.LookupEnv)
		if err != nil {
			return err
		}
		limits, err := config.LoadGovernor(os.LookupEnv)
		if err != nil {
			return err
		}
		_, store, closeStore, err := command.OpenProjectionStore(ctx, db, limits, m)
		if err != nil {
			return err
		}
		defer closeStore()
		var last time.Time
		return store.Rebuild(ctx, hitchstore.RebuildOptions{RunID: opts.RunID, CheckpointFile: opts.CheckpointFile, Resume: opts.Resume, Progress: func(p hitchstore.RebuildProgress) {
			m.Rebuild(p.Pages, p.Records, p.Done)
			if p.Done || time.Since(last) >= 10*time.Second {
				slog.Info("projection rebuild", "pages", p.Pages, "records", p.Records, "complete", p.Done)
				last = time.Now()
			}
		}})
	})
}
