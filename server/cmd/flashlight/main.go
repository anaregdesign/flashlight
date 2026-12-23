package main

import (
	"context"
	"errors"
	"net"
	"os"

	"github.com/anaregdesign/camp/workerpool"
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
	product := config.WithNamespaces(config.Standalone(settings, server), open)
	var workersConfig hosting.WorkersConfig
	if settings.Workloads.Selected() {
		workersConfig, err = hosting.LoadWorkers(lookup)
		if err != nil {
			return err
		}
		product = hosting.WithWorkers(product, workersConfig)
	}
	runtime, err := hosting.Open(ctx, product)
	if err != nil {
		return err
	}
	defer runtime.Close()
	var pool *workerpool.Pool
	var workers *hosting.Workers
	if settings.Workloads.Selected() {
		workers, err = hosting.OpenWorkers(ctx, runtime, workersConfig)
		if err != nil {
			return err
		}
		defer workers.Close()
		pool, err = workerpool.New(workerpool.DefaultLimits())
		if err != nil {
			return err
		}
		if err = workers.RegisterWorkers(pool); err != nil {
			return err
		}
	}
	listener, err := listen("tcp", settings.HTTP.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	if pool == nil {
		return server.Serve(ctx, listener, serverRoutes(runtime))
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	poolDone := make(chan error, 1)
	go func() {
		err := pool.Run(runCtx)
		poolDone <- err
		if err != nil {
			cancel()
		}
	}()
	serveErr := server.Serve(runCtx, listener, serverRoutes(runtime))
	cancel()
	return errors.Join(serveErr, <-poolDone)
}

func serverRoutes(runtime *hosting.Runtime) httpserver.Routes {
	path, handler := runtime.Handler()
	return httpserver.Routes{
		DocumentPath: path, DocumentHandler: handler, MetricsHandler: runtime.Metrics(),
		Ready: runtime.Ready, Drain: runtime.Drain,
	}
}
