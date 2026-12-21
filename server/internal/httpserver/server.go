// Package httpserver owns the Flashlight HTTP transport and lifecycle.
package httpserver

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// Config defines the listener policy and the admitted RPC workload.
type Config struct {
	Address            string
	TLSCertFile        string
	TLSKeyFile         string
	ClientCAFile       string
	DocumentClientURIs []string
	MetricsClientURIs  []string
	ProbeClientURIs    []string
	ChangeGroups       []ChangeBinding

	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	RequestTimeout    time.Duration
	ShutdownTimeout   time.Duration
	MaxInFlight       int
	MaxHeaderBytes    int
}

// Routes supplies the application's existing handlers and storage health signal.
type Routes struct {
	DocumentPath    string
	DocumentHandler http.Handler
	MetricsHandler  http.Handler
	Ready           func(context.Context) bool
	Drain           func()
}

// Server serves one instance of the Flashlight HTTP endpoint.
type Server struct {
	config   Config
	auth     *Access
	tlsFiles *tlsFiles
	draining atomic.Bool
}

// New validates the listener policy and reads TLS material before serving.
func New(config Config) (*Server, error) {
	if _, _, err := net.SplitHostPort(config.Address); err != nil {
		return nil, err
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
	auth, err := NewAccess(config)
	if err != nil {
		return nil, err
	}
	files, err := newTLSFiles(config)
	if err != nil {
		return nil, err
	}
	return &Server{config: config, auth: auth, tlsFiles: files}, nil
}

func (s *Server) Access() *Access { return s.auth }

// Handler registers the application routes with the server's transport policy.
func (s *Server) Handler(routes Routes) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(routes.DocumentPath, routes.DocumentHandler)
	if routes.MetricsHandler != nil {
		mux.Handle("GET /metrics", routes.MetricsHandler)
	}
	mux.Handle("GET /readyz", s.auth.protectHealth(readiness(routes.Ready, &s.draining)))
	mux.Handle("GET /livez", s.auth.protectHealth(http.HandlerFunc(liveness)))
	return mux
}

func liveness(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	response.WriteHeader(http.StatusNoContent)
}

// Serve uses the supplied listener until it fails or ctx ends.
// Construct a new Server for each serving lifecycle.
func (s *Server) Serve(ctx context.Context, listener net.Listener, routes Routes) error {
	server := &http.Server{
		Addr:              s.config.Address,
		Handler:           s.Handler(routes),
		ReadHeaderTimeout: min(s.config.ReadHeaderTimeout, s.config.ReadTimeout),
		ReadTimeout:       s.config.ReadTimeout,
		WriteTimeout:      s.config.WriteTimeout,
		IdleTimeout:       s.config.IdleTimeout,
		MaxHeaderBytes:    s.config.MaxHeaderBytes,
	}
	server.TLSConfig = s.tlsFiles.configForServer(server)
	watchContext, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go s.tlsFiles.watch(watchContext)
	return runHTTP(ctx, server, func() error {
		return server.ServeTLS(listener, "", "")
	}, &s.draining, s.config.ShutdownTimeout, routes.Drain)
}

func runHTTP(ctx context.Context, server *http.Server, start func() error, draining *atomic.Bool, shutdownTimeout time.Duration, drain func()) error {
	stopped := make(chan error, 1)
	go func() { stopped <- start() }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
	}
	draining.Store(true)
	if drain != nil {
		drain()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	shutdownErr := server.Shutdown(shutdown)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	} else if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
		shutdownErr = err
	}
	return shutdownErr
}
