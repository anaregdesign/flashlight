package command

import (
	"context"
	"net"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/governor"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/operations"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func Background(run func(context.Context, *operations.Metrics) error) {
	Main(func(ctx context.Context) error {
		addr, err := config.LoadMetrics(os.LookupEnv)
		if err != nil {
			return err
		}
		if addr == "" {
			return run(ctx, nil)
		}
		listener, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		defer listener.Close()
		m := operations.New()
		return httpserver.ServeBackground(ctx, listener, m.Handler(), func(ctx context.Context) error { return run(ctx, m) })
	})
}

// WithProjection owns the shared resources for one worker or repair.
func WithProjection(ctx context.Context, db config.Database, m *operations.Metrics, run func(*hitch.Keyspace, *hitchstore.Store) error) error {
	settings, err := config.LoadGovernor(os.LookupEnv)
	if err != nil {
		return err
	}
	client, space, err := OpenHitch(db)
	if err != nil {
		return err
	}
	defer client.Close()
	store, err := hitchstore.Open(ctx, space, nil)
	if err != nil {
		return err
	}
	lifetime, cancel := context.WithCancel(ctx)
	defer cancel()
	gate, err := governor.New(lifetime, settings)
	if err != nil {
		return err
	}
	m.ObserveGate(gate)
	store.ConfigureProjection(gate, m)
	return run(space, store)
}
