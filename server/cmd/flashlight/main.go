package main

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return serve(ctx, os.LookupEnv, net.Listen, openDatabase)
	})
}

type database interface {
	document.Store
	WatchHealth(context.Context) func()
	Unready() bool
}

func openDatabase(ctx context.Context, settings config.Database, observer *metrics.Metrics) (database, func(), error) {
	client, space, err := command.OpenHitch(settings)
	if err != nil {
		return nil, nil, err
	}
	store, err := hitchstore.Open(ctx, space, observer)
	if err != nil {
		client.Close()
		return nil, nil, err
	}
	return store, client.Close, nil
}

func serve(ctx context.Context, lookup config.Lookup, listen func(string, string) (net.Listener, error),
	open func(context.Context, config.Database, *metrics.Metrics) (database, func(), error)) error {
	settings, err := config.LoadServer(lookup)
	if err != nil {
		return err
	}
	settings.HTTP.MaxMessageBytes = connectapi.MaxMessageBytes
	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		return err
	}
	telemetry := metrics.New()
	store, closeStore, err := open(ctx, settings.Database, telemetry)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer closeStore()

	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	stopHealthWatch := store.WatchHealth(ctx)
	defer stopHealthWatch()
	return server.Serve(ctx, listener, serverRoutes(store, telemetry))
}

func serverRoutes(store database, telemetry *metrics.Metrics) httpserver.Routes {
	service := document.NewService(store)
	path, handler := connectapi.NewHandler(service, telemetry.Interceptor())
	return httpserver.Routes{
		DocumentPath:     path,
		DocumentHandler:  telemetry.ObserveDocumentHTTP(handler),
		MetricsHandler:   telemetry.Handler(),
		Unready:          store.Unready,
		ObserveRejection: telemetry.ObserveAdmissionRejection,
	}
}
