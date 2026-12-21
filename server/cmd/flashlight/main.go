package main

import (
	"context"
	"net"
	"os"

	"github.com/anaregdesign/flashlight/server/hosting"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

func main() {
	command.Main(func(ctx context.Context) error {
		return serve(ctx, os.LookupEnv, net.Listen, nil)
	})
}

func serve(ctx context.Context, lookup config.Lookup, listen func(string, string) (net.Listener, error),
	open config.OpenNamespaces) error {
	settings, err := config.LoadServer(lookup)
	if err != nil {
		return err
	}
	server, err := httpserver.New(settings.HTTP)
	if err != nil {
		return err
	}
	runtime, err := hosting.Open(ctx, config.WithNamespaces(config.Standalone(settings, server), open))
	if err != nil {
		return err
	}
	defer runtime.Close()
	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	return server.Serve(ctx, listener, serverRoutes(runtime))
}

func serverRoutes(runtime *hosting.Runtime) httpserver.Routes {
	path, handler := runtime.Handler()
	return httpserver.Routes{
		DocumentPath: path, DocumentHandler: handler, MetricsHandler: runtime.Metrics(),
		Ready: runtime.Ready, Drain: runtime.Drain,
	}
}
