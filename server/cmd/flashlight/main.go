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

	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout); err != nil {
		log.Fatal(err)
	}
}

const usage = `Usage: flashlight [init|backup|verify-backup|restore|compact|help]
       flashlight index create|list|rebuild|drop

Without a command, Flashlight serves the Document API.
Set parameters through environment variables. See docs/configuration.md.
`

func run(ctx context.Context, args []string, lookup config.Lookup, output io.Writer) error {
	if len(args) == 0 {
		return serve(ctx, lookup, net.Listen)
	}
	if args[0] == "index" {
		if len(args) != 2 {
			return errors.New("use flashlight index create|list|rebuild|drop and configure it through environment variables")
		}
		return runIndexMaintenance(ctx, args[1], lookup, output)
	}
	if len(args) != 1 {
		return errors.New("unexpected arguments. Set parameters through environment variables (see flashlight help)")
	}
	switch args[0] {
	case "help":
		_, err := io.WriteString(output, usage)
		return err
	case "init", "backup", "verify-backup", "restore", "compact":
		return runMaintenance(ctx, args[0], lookup, output)
	default:
		return errors.New("unknown command. See flashlight help")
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

	telemetry := metrics.New()
	store, err := settings.Database.Options.OpenExistingWithObserver(ctx, settings.Database.DataDir, telemetry)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	return server.Serve(ctx, listener, serverRoutes(store, telemetry), store.FenceSignal())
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
