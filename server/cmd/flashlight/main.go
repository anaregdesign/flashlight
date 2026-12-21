package main

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return serve(ctx, os.LookupEnv, net.Listen, openDatabases)
	})
}

func openDatabases(settings config.Server) ([]hitchstore.Keyspace, func(), error) {
	client, err := command.NewHitch(settings.Database)
	if err != nil {
		return nil, nil, err
	}
	spaces := make([]hitchstore.Keyspace, len(settings.Databases))
	for i, name := range settings.Databases {
		spaces[i], err = client.Keyspace(name)
		if err != nil {
			client.Close()
			return nil, nil, fmt.Errorf("database %q: %w", name, err)
		}
	}
	return spaces, client.Close, nil
}

func serve(ctx context.Context, lookup config.Lookup, listen func(string, string) (net.Listener, error),
	open func(config.Server) ([]hitchstore.Keyspace, func(), error)) error {
	settings, err := config.LoadServer(lookup)
	if err != nil {
		return err
	}
	settings.HTTP.MaxMessageBytes = direct.MaxMessageBytes
	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		return err
	}
	telemetry := metrics.New()
	sampleContext, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := telemetry.PublishApplyLatency(sampleContext, settings.ApplyLatencyOutput); err != nil {
		return err
	}
	spaces, closeStore, err := open(settings)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer closeStore()
	runtime, err := direct.Open(ctx, direct.Config{Databases: spaces, Callers: server.Callers(), Observer: telemetry})
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer runtime.Close()

	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	return server.Serve(ctx, listener, serverRoutes(runtime, telemetry))
}

func serverRoutes(runtime *direct.Runtime, telemetry *metrics.Metrics) httpserver.Routes {
	path, handler := runtime.Handler(httpserver.Caller, telemetry.Interceptor())
	return httpserver.Routes{
		DocumentPath:     path,
		DocumentHandler:  telemetry.ObserveDocumentHTTP(handler),
		MetricsHandler:   telemetry.Handler(),
		Ready:            runtime.Ready,
		ObserveRejection: telemetry.ObserveAdmissionRejection,
	}
}
