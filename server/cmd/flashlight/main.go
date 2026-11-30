package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "init", "backup", "verify-backup", "restore", "compact":
			return runMaintenance(ctx, args[0], args[1:], os.Stdout)
		case "index":
			return runIndexMaintenance(ctx, args[1:], os.Stdout)
		}
	}
	return serve(ctx, args, net.Listen)
}

func serve(ctx context.Context, args []string, listen func(string, string) (net.Listener, error)) (err error) {
	data, config, err := parseServeArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	server, err := httpserver.New(config)
	if err != nil {
		return err
	}

	telemetry := metrics.New()
	store, err := tarpstore.OpenExistingWithObserver(ctx, data, telemetry)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	listener, err := listen("tcp", config.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	return server.Serve(ctx, listener, serverRoutes(store, telemetry), store.FenceSignal())
}

func parseServeArgs(args []string) (string, httpserver.Config, error) {
	flags := flag.NewFlagSet("flashlight", flag.ContinueOnError)
	data := flags.String("data", "", "Path to the database directory (required)")
	config := httpserver.DefaultConfig(connectapi.MaxMessageBytes)
	flags.StringVar(&config.Address, "listen", config.Address, "HTTP listen address")
	flags.StringVar(&config.TLSCertFile, "tls-cert", "", "Path to the TLS certificate")
	flags.StringVar(&config.TLSKeyFile, "tls-key", "", "Path to the TLS private key")
	flags.Func("tls-client-ca", "PEM CA bundle used to verify TLS clients", func(path string) error {
		if path == "" {
			return errors.New("client CA file path is empty")
		}
		config.ClientCAFile = path
		return nil
	})
	flags.Func("tls-document-client-uri", "Exact URI SAN allowed to use the Document API (repeatable)", func(uri string) error {
		config.DocumentClientURIs = append(config.DocumentClientURIs, uri)
		return nil
	})
	flags.Func("tls-metrics-client-uri", "Exact URI SAN allowed to scrape metrics (repeatable)", func(uri string) error {
		config.MetricsClientURIs = append(config.MetricsClientURIs, uri)
		return nil
	})
	flags.DurationVar(&config.ReadTimeout, "read-timeout", config.ReadTimeout, "Maximum time to read an HTTP request including its body")
	flags.DurationVar(&config.WriteTimeout, "write-timeout", config.WriteTimeout, "Maximum time for an HTTP response")
	flags.DurationVar(&config.IdleTimeout, "idle-timeout", config.IdleTimeout, "Maximum idle keep-alive time")
	flags.DurationVar(&config.RequestTimeout, "request-timeout", config.RequestTimeout, "Maximum time a document request may wait before or during cancellable work")
	flags.IntVar(&config.MaxInFlight, "max-in-flight", config.MaxInFlight, "Maximum number of admitted document requests")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: flashlight -data DB [server options]")
		fmt.Fprintln(flags.Output(), "       flashlight init -data NEW_DB")
		fmt.Fprintln(flags.Output(), "       flashlight backup -data DB -backup IMAGE")
		fmt.Fprintln(flags.Output(), "       flashlight verify-backup -backup IMAGE")
		fmt.Fprintln(flags.Output(), "       flashlight restore -backup IMAGE -data NEW_DB")
		fmt.Fprintln(flags.Output(), "       flashlight compact -data DB")
		fmt.Fprintln(flags.Output(), "       flashlight index create|list|rebuild|drop [options]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return "", httpserver.Config{}, err
	}
	if *data == "" || flags.NArg() != 0 {
		return "", httpserver.Config{}, errors.New("provide the database directory with -data")
	}
	return *data, config, nil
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
