package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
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
	flags := flag.NewFlagSet("flashlight", flag.ContinueOnError)
	data := flags.String("data", "", "Path to the database directory (required)")
	address := flags.String("listen", "127.0.0.1:8080", "HTTP listen address")
	cert := flags.String("tls-cert", "", "Path to the TLS certificate")
	key := flags.String("tls-key", "", "Path to the TLS private key")
	var authOptions clientAuthOptions
	authOptions.bindFlags(flags)
	limits := defaultRequestLimits()
	limits.bindFlags(flags)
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
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *data == "" || flags.NArg() != 0 {
		return errors.New("provide the database directory with -data")
	}
	if (*cert == "") != (*key == "") {
		return errors.New("provide both -tls-cert and -tls-key")
	}
	host, _, err := net.SplitHostPort(*address)
	if err != nil {
		return err
	}
	ip, _ := netip.ParseAddr(host)
	if *cert == "" && !ip.Unmap().IsLoopback() {
		return errors.New("a listener outside loopback requires TLS")
	}
	if err := limits.validate(); err != nil {
		return err
	}
	auth, err := authOptions.load(*cert != "")
	if err != nil {
		return err
	}

	telemetry := metrics.New()
	store, err := tarpstore.OpenExistingWithObserver(ctx, *data, telemetry)
	if err != nil {
		return fmt.Errorf("open existing database: %w", err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	var draining atomic.Bool
	server := &http.Server{
		Addr:              *address,
		Handler:           newHandler(store, telemetry, auth, limits, &draining),
		TLSConfig:         auth.tlsConfig(),
		ReadHeaderTimeout: min(5*time.Second, limits.readTimeout),
		ReadTimeout:       limits.readTimeout,
		WriteTimeout:      limits.writeTimeout,
		IdleTimeout:       limits.idleTimeout,
	}
	listener, err := listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	return runHTTP(ctx, server, func() error {
		if *cert != "" {
			return server.ServeTLS(listener, *cert, *key)
		}
		return server.Serve(listener)
	}, &draining, store.FenceSignal())
}

var errStorageFenced = errors.New("storage is fenced and requires restart")

func runHTTP(ctx context.Context, server *http.Server, start func() error, draining *atomic.Bool, fenced <-chan struct{}) error {
	stopped := make(chan error, 1)
	go func() { stopped <- start() }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
	case <-fenced:
	}
	draining.Store(true)
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(shutdown)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	} else if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
		shutdownErr = err
	}
	select {
	case <-fenced:
		return errors.Join(errStorageFenced, shutdownErr)
	default:
		return shutdownErr
	}
}

func newHandler(store *tarpstore.Store, telemetry *metrics.Metrics, auth *clientAuth, limits requestLimits, draining *atomic.Bool) http.Handler {
	telemetry.RegisterTarp(store)

	mux := http.NewServeMux()
	service := document.NewService(store)
	path, handler := connectapi.NewHandler(service, telemetry.Interceptor())
	mux.Handle(path, auth.protectDocument(limitDocumentRequests(handler, telemetry, limits, draining)))
	mux.Handle("GET /metrics", auth.protectMetrics(telemetry.Handler()))
	mux.Handle("GET /readyz", auth.protectHealth(readiness(store.Fenced, draining)))
	mux.Handle("GET /livez", auth.protectHealth(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Cache-Control", "no-store")
		response.WriteHeader(http.StatusNoContent)
	})))
	return mux
}
