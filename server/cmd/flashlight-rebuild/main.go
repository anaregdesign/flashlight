package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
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
		return command.WithProjection(ctx, db, m, func(_ *hitch.Keyspace, store *hitchstore.Store) error {
			var last time.Time
			return store.Rebuild(ctx, hitchstore.RebuildOptions{RunID: opts.RunID, CheckpointFile: opts.CheckpointFile, Resume: opts.Resume, Progress: func(p hitchstore.RebuildProgress) {
				m.Rebuild(p.Pages, p.Records, p.Done)
				if p.Done || time.Since(last) >= 10*time.Second {
					slog.Info("projection rebuild", "pages", p.Pages, "records", p.Records, "complete", p.Done)
					last = time.Now()
				}
			}})
		})
	})
}
