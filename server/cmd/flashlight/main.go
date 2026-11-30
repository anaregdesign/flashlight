package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"

	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/adminapi"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return serve(ctx, os.LookupEnv, net.Listen)
	})
}

func serve(ctx context.Context, lookup config.Lookup, listen func(string, string) (net.Listener, error)) (err error) {
	settings, err := config.LoadServer(lookup)
	if err != nil {
		return err
	}
	settings.HTTP.MaxMessageBytes = connectapi.MaxMessageBytes
	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		return err
	}
	var adminDir string
	if settings.AdminDir != "" {
		adminDir, err = resolveAdminDirectory(settings.AdminDir, settings.Database.DataDir)
		if err != nil {
			return err
		}
	}

	telemetry := metrics.New()
	store, err := settings.Database.Options.OpenExistingWithObserver(ctx, settings.Database.DataDir, telemetry)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	routes := serverRoutes(store, telemetry)
	if adminDir != "" {
		manager, openErr := admin.Open(adminDir, store)
		if openErr != nil {
			return fmt.Errorf("open Admin API state: %w", openErr)
		}
		defer func() { err = errors.Join(err, manager.Close()) }()
		routes.AdminPath, routes.AdminHandler = adminapi.NewHandler(manager, store, httpserver.AdminActor)
		routes.AdminReadProcedure = adminapi.IsReadProcedure
	}

	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	stopHealthWatch := store.WatchHealth(ctx)
	defer stopHealthWatch()
	return server.Serve(ctx, listener, routes, store.FenceSignal())
}

func serverRoutes(store *tarpstore.Store, telemetry *metrics.Metrics) httpserver.Routes {
	telemetry.RegisterTarp(store)
	service := document.NewService(store)
	path, handler := connectapi.NewHandler(service, telemetry.Interceptor())
	return httpserver.Routes{
		DocumentPath:     path,
		DocumentHandler:  telemetry.ObserveDocumentHTTP(handler),
		MetricsHandler:   telemetry.Handler(),
		Fenced:           store.Fenced,
		ObserveRejection: telemetry.ObserveAdmissionRejection,
	}
}
