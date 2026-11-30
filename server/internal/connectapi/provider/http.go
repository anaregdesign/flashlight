package provider

import (
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

// NewHandler constructs the ConnectRPC mount for the document service.
func NewHandler(service *document.Service, interceptors ...connect.Interceptor) (string, http.Handler) {
	return connectapi.NewHandler(service, interceptors...)
}

// NewServer constructs the HTTP server for the configured listener.
func NewServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
}
