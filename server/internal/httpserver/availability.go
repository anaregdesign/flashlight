package httpserver

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
)

// Allow transport framing in addition to the encoded RPC message.
const httpFramingAllowance = 64 << 10

func limitDocumentRequests(next http.Handler, observeRejection func(string), config Config, draining *atomic.Bool) http.Handler {
	admitted := make(chan struct{}, config.MaxInFlight)
	maxHTTPBodyBytes := config.MaxMessageBytes + httpFramingAllowance
	boundedBody := http.MaxBytesHandler(next, maxHTTPBodyBytes)
	writer := connect.NewErrorWriter()
	reject := func(response http.ResponseWriter, request *http.Request, reason string, code connect.Code, message string) {
		if observeRejection != nil {
			observeRejection(reason)
		}
		closeEarlyHTTP1(response, request)
		_ = writer.Write(response, request, connect.NewError(code, errors.New(message)))
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if draining.Load() {
			reject(response, request, "draining", connect.CodeUnavailable, "server is draining")
			return
		}
		if request.ContentLength > maxHTTPBodyBytes {
			reject(response, request, "body_limit", connect.CodeResourceExhausted, "request body is too large")
			return
		}
		select {
		case admitted <- struct{}{}:
			defer func() { <-admitted }()
		default:
			reject(response, request, "overloaded", connect.CodeResourceExhausted, "too many requests in progress")
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), config.RequestTimeout)
		defer cancel()
		boundedBody.ServeHTTP(response, request.WithContext(ctx))
	})
}

// A rejected HTTP/1 request can have an unread body. Closing the connection
// allows net/http to send the response without waiting to drain that body.
func closeEarlyHTTP1(response http.ResponseWriter, request *http.Request) {
	if request.ProtoMajor == 1 {
		response.Header().Set("Connection", "close")
		_ = http.NewResponseController(response).SetReadDeadline(time.Now())
	}
}

func readiness(fenced func() bool, draining *atomic.Bool) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Cache-Control", "no-store")
		if draining.Load() || (fenced != nil && fenced()) {
			http.Error(response, "database is not ready", http.StatusServiceUnavailable)
			return
		}
		response.WriteHeader(http.StatusNoContent)
	})
}
