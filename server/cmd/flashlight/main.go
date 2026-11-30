package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/adminapi"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func main() {
	if len(os.Args) != 1 {
		log.Fatal("Flashlight accepts no command-line arguments. Configure it with FLASHLIGHT_* environment variables.")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.LookupEnv, os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, lookup config.Lookup, output io.Writer) error {
	operation, err := config.LoadOperation(lookup)
	if err != nil {
		return err
	}
	switch operation {
	case config.OperationServe:
		return serve(ctx, lookup, net.Listen)
	case config.OperationInit, config.OperationBackup, config.OperationVerifyBackup, config.OperationRestore, config.OperationCompact:
		return runMaintenance(ctx, operation, lookup, output)
	case config.OperationIndexCreate, config.OperationIndexList, config.OperationIndexRebuild, config.OperationIndexDrop:
		return runIndexMaintenance(ctx, operation, lookup, output)
	default:
		return fmt.Errorf("operation %q has no handler", operation)
	}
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
	return server.Serve(ctx, listener, routes, store.FenceSignal())
}

func serverRoutes(store *tarpstore.Store, telemetry *metrics.Metrics) httpserver.Routes {
	telemetry.RegisterTarp(store)
	service := document.NewService(store)
	path, handler := connectapi.NewHandler(service, telemetry.Interceptor())
	return httpserver.Routes{
		DocumentPath:     path,
		DocumentHandler:  handler,
		MetricsHandler:   telemetry.Handler(),
		Fenced:           store.Fenced,
		ObserveRejection: telemetry.ObserveAdmissionRejection,
	}
}
