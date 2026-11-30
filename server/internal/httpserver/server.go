// Package httpserver owns the Flashlight HTTP transport and lifecycle.
package httpserver

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"
)

// Config defines the listener policy and the admitted RPC workload.
type Config struct {
	Address                 string
	TLSCertFile             string
	TLSKeyFile              string
	ClientCAFile            string
	DocumentClientURIs      []string
	MetricsClientURIs       []string
	ProbeClientURIs         []string
	AdminReaderClientURIs   []string
	AdminOperatorClientURIs []string

	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	RequestTimeout    time.Duration
	ShutdownTimeout   time.Duration
	MaxInFlight       int
	MaxHeaderBytes    int
	MaxMessageBytes   int64
}

// Routes supplies the application's existing handlers and storage health signal.
type Routes struct {
	DocumentPath       string
	DocumentHandler    http.Handler
	MetricsHandler     http.Handler
	Fenced             func() bool
	ObserveRejection   func(string)
	AdminPath          string
	AdminHandler       http.Handler
	AdminReadProcedure func(string) bool
}

// Server serves one instance of the Flashlight HTTP endpoint.
type Server struct {
	config   Config
	auth     *clientAuth
	tlsFiles *tlsFiles
	draining atomic.Bool
}

// New validates the listener policy and reads TLS material before serving.
func New(config Config) (*Server, error) {
	if (config.TLSCertFile == "") != (config.TLSKeyFile == "") {
		return nil, errors.New("configure both the TLS certificate and private key")
	}
	host, _, err := net.SplitHostPort(config.Address)
	if err != nil {
		return nil, err
	}
	ip, _ := netip.ParseAddr(host)
	if config.TLSCertFile == "" && !ip.Unmap().IsLoopback() {
		return nil, errors.New("a listener outside loopback requires TLS")
	}
	if config.ReadHeaderTimeout <= 0 || config.ReadTimeout <= 0 || config.WriteTimeout <= 0 ||
		config.IdleTimeout <= 0 || config.RequestTimeout <= 0 || config.ShutdownTimeout <= 0 {
		return nil, errors.New("HTTP timeouts must be positive")
	}
	if config.MaxInFlight <= 0 {
		return nil, errors.New("maximum in-flight requests must be positive")
	}
	if config.MaxHeaderBytes <= 0 || config.MaxHeaderBytes > math.MaxInt32 {
		return nil, errors.New("invalid HTTP header size limit")
	}
	if config.MaxMessageBytes <= 0 || config.MaxMessageBytes > math.MaxInt64-httpFramingAllowance {
		return nil, errors.New("invalid RPC message size limit")
	}
	auth, err := loadClientAuth(config)
	if err != nil {
		return nil, err
	}
	server := &Server{config: config, auth: auth}
	if config.TLSCertFile != "" {
		server.tlsFiles, err = newTLSFiles(config)
		if err != nil {
			return nil, err
		}
	}
	return server, nil
}

// Handler registers the application routes with the server's transport policy.
func (s *Server) Handler(routes Routes) http.Handler {
	mux := http.NewServeMux()
	document := limitRPCRequests(routes.DocumentHandler, routes.ObserveRejection, s.config, &s.draining)
	mux.Handle(routes.DocumentPath, s.auth.protectDocument(document))
	if routes.AdminHandler != nil {
		admin := limitRPCRequests(routes.AdminHandler, nil, s.config, &s.draining)
		mux.Handle(routes.AdminPath, s.auth.protectAdmin(admin, routes.AdminReadProcedure))
	}
	if routes.MetricsHandler != nil {
		mux.Handle("GET /metrics", s.auth.protectMetrics(routes.MetricsHandler))
	}
	mux.Handle("GET /readyz", s.auth.protectHealth(readiness(routes.Fenced, &s.draining)))
	mux.Handle("GET /livez", s.auth.protectHealth(http.HandlerFunc(liveness)))
	return mux
}

func liveness(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	response.WriteHeader(http.StatusNoContent)
}

// Serve uses the supplied listener until it fails, ctx ends, or storage fences.
// Construct a new Server for each serving lifecycle.
func (s *Server) Serve(ctx context.Context, listener net.Listener, routes Routes, fenced <-chan struct{}) error {
	server := &http.Server{
		Addr:              s.config.Address,
		Handler:           s.Handler(routes),
		ReadHeaderTimeout: min(s.config.ReadHeaderTimeout, s.config.ReadTimeout),
		ReadTimeout:       s.config.ReadTimeout,
		WriteTimeout:      s.config.WriteTimeout,
		IdleTimeout:       s.config.IdleTimeout,
		MaxHeaderBytes:    s.config.MaxHeaderBytes,
	}
	if s.tlsFiles != nil {
		server.TLSConfig = s.tlsFiles.configForServer(server)
		watchContext, stopWatch := context.WithCancel(ctx)
		defer stopWatch()
		go s.tlsFiles.watch(watchContext)
	}
	return runHTTP(ctx, server, func() error {
		if s.tlsFiles != nil {
			return server.ServeTLS(listener, "", "")
		}
		return server.Serve(listener)
	}, &s.draining, fenced, s.config.ShutdownTimeout)
}

// ErrStorageFenced reports a terminal storage fence after HTTP drain.
var ErrStorageFenced = errors.New("storage is fenced and requires restart")

func runHTTP(ctx context.Context, server *http.Server, start func() error, draining *atomic.Bool, fenced <-chan struct{}, shutdownTimeout time.Duration) error {
	stopped := make(chan error, 1)
	go func() { stopped <- start() }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
	case <-fenced:
	}
	draining.Store(true)
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	shutdownErr := server.Shutdown(shutdown)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	} else if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
		shutdownErr = err
	}
	select {
	case <-fenced:
		return errors.Join(ErrStorageFenced, shutdownErr)
	default:
		return shutdownErr
	}
}
