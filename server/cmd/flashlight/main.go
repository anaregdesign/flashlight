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
		return serve(ctx, os.LookupEnv, net.Listen, openDatabases)
	})
}

type database interface {
	document.Store
	WatchHealth(context.Context) func()
	Unready() bool
}

type databases map[string]database

func openDatabases(ctx context.Context, settings config.Server, observer *metrics.Metrics) (databases, func(), error) {
	client, err := command.NewHitch(settings.Database)
	if err != nil {
		return nil, nil, err
	}
	stores := make(databases, len(settings.Databases))
	for _, name := range settings.Databases {
		space, err := client.Keyspace(name)
		if err == nil {
			stores[name], err = hitchstore.Open(ctx, space, observer)
		}
		if err != nil {
			client.Close()
			return nil, nil, fmt.Errorf("database %q: %w", name, err)
		}
	}
	return stores, client.Close, nil
}

func serve(ctx context.Context, lookup config.Lookup, listen func(string, string) (net.Listener, error),
	open func(context.Context, config.Server, *metrics.Metrics) (databases, func(), error)) error {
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
	stores, closeStore, err := open(ctx, settings, telemetry)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer closeStore()

	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	for _, store := range stores {
		stopHealthWatch := store.WatchHealth(ctx)
		defer stopHealthWatch()
	}
	return server.Serve(ctx, listener, serverRoutes(stores, telemetry))
}

func serverRoutes(stores databases, telemetry *metrics.Metrics) httpserver.Routes {
	services := make(connectapi.Registry, len(stores))
	for name, store := range stores {
		services[name] = document.NewService(name, store)
	}
	path, handler := connectapi.NewHandler(services, telemetry.Interceptor())
	return httpserver.Routes{
		DocumentPath:    path,
		DocumentHandler: telemetry.ObserveDocumentHTTP(handler),
		MetricsHandler:  telemetry.Handler(),
		Unready: func() bool {
			for _, store := range stores {
				if store.Unready() {
					return true
				}
			}
			return false
		},
		ObserveRejection: telemetry.ObserveAdmissionRejection,
	}
}
