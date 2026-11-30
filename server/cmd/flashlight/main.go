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
	"syscall"
	"time"

	connectprovider "github.com/anaregdesign/flashlight/server/internal/connectapi/provider"
	documentprovider "github.com/anaregdesign/flashlight/server/internal/document/provider"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	metricsprovider "github.com/anaregdesign/flashlight/server/internal/metrics/provider"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
	storeprovider "github.com/anaregdesign/flashlight/server/internal/tarpstore/provider"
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
		case "backup", "verify-backup", "restore", "compact":
			return runMaintenance(ctx, args[0], args[1:], os.Stdout)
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
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: flashlight -data DB [server options]")
		fmt.Fprintln(flags.Output(), "       flashlight backup -data DB -backup IMAGE")
		fmt.Fprintln(flags.Output(), "       flashlight verify-backup -backup IMAGE")
		fmt.Fprintln(flags.Output(), "       flashlight restore -backup IMAGE -data NEW_DB")
		fmt.Fprintln(flags.Output(), "       flashlight compact -data DB")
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

	telemetry := metricsprovider.NewMetrics()
	store, err := storeprovider.OpenStore(ctx, *data, telemetry)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	server := connectprovider.NewServer(*address, newHandler(store, telemetry))
	listener, err := listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	stopped := make(chan error, 1)
	go func() {
		if *cert != "" {
			stopped <- server.ServeTLS(listener, *cert, *key)
			return
		}
		stopped <- server.Serve(listener)
	}()

	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return errors.Join(err, server.Close())
		}
		err := <-stopped
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func newHandler(store *tarpstore.Store, telemetry *metrics.Metrics) http.Handler {
	telemetry.RegisterTarp(store)

	mux := http.NewServeMux()
	service := documentprovider.NewService(store)
	path, handler := connectprovider.NewHandler(service, telemetry.Interceptor())
	mux.Handle(path, handler)
	mux.Handle("GET /metrics", telemetry.Handler())
	return mux
}
