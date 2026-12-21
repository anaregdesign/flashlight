package command

import (
	"context"
	"net"
	"os"

	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func Background(run func(context.Context, *operations.Metrics) error) {
	Main(func(ctx context.Context) error {
		metrics, err := config.LoadMetrics(os.LookupEnv)
		if err != nil {
			return err
		}
		if metrics.Address == "" {
			return run(ctx, nil)
		}
		listener, err := net.Listen("tcp", metrics.Address)
		if err != nil {
			return err
		}
		defer listener.Close()
		m := operations.New()
		return httpserver.ServeBackground(ctx, listener, metrics, m.Handler(), func(ctx context.Context) error { return run(ctx, m) })
	})
}

// OpenProjectionStore opens an existing manifest for projection or repair.
// The startup context can expire independently of the returned resources.
func OpenProjectionStore(ctx context.Context, db config.Namespace, settings governor.Config, m *operations.Metrics) (*hitch.Keyspace, *hitchstore.Store, func(), error) {
	client, space, err := OpenHitch(db)
	if err != nil {
		return nil, nil, nil, err
	}
	store, err := hitchstore.Open(ctx, space, nil)
	if err != nil {
		client.Close()
		return nil, nil, nil, err
	}
	lifetime, cancel := context.WithCancel(context.Background())
	release := func() { cancel(); client.Close() }
	gate, err := governor.New(lifetime, settings)
	if err != nil {
		release()
		return nil, nil, nil, err
	}
	m.ObserveGate(gate)
	store.ConfigureProjection(gate, m)
	return space, store, release, nil
}
