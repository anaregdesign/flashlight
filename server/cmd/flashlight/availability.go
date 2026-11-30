package main

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
)

// Leave room for transport framing in addition to the encoded RPC message.
const maxHTTPBodyBytes = document.MaxMessageBytes + (64 << 10)

type requestLimits struct {
	readTimeout    time.Duration
	writeTimeout   time.Duration
	idleTimeout    time.Duration
	requestTimeout time.Duration
	maxInFlight    int
}

func defaultRequestLimits() requestLimits {
	return requestLimits{
		readTimeout:    15 * time.Second,
		writeTimeout:   30 * time.Second,
		idleTimeout:    60 * time.Second,
		requestTimeout: 20 * time.Second,
		maxInFlight:    32,
	}
}

func (limits *requestLimits) bindFlags(flags *flag.FlagSet) {
	flags.DurationVar(&limits.readTimeout, "read-timeout", limits.readTimeout, "Maximum time to read an HTTP request including its body")
	flags.DurationVar(&limits.writeTimeout, "write-timeout", limits.writeTimeout, "Maximum time for an HTTP response")
	flags.DurationVar(&limits.idleTimeout, "idle-timeout", limits.idleTimeout, "Maximum idle keep-alive time")
	flags.DurationVar(&limits.requestTimeout, "request-timeout", limits.requestTimeout, "Maximum time a document request may wait before or during cancellable work")
	flags.IntVar(&limits.maxInFlight, "max-in-flight", limits.maxInFlight, "Maximum number of admitted document requests")
}

func (limits requestLimits) validate() error {
	if limits.readTimeout <= 0 || limits.writeTimeout <= 0 || limits.idleTimeout <= 0 || limits.requestTimeout <= 0 {
		return errors.New("request timeouts must be positive")
	}
	if limits.maxInFlight <= 0 {
		return errors.New("max-in-flight must be positive")
	}
	return nil
}

func limitDocumentRequests(next http.Handler, telemetry *metrics.Metrics, limits requestLimits, draining *atomic.Bool) http.Handler {
	admitted := make(chan struct{}, limits.maxInFlight)
	boundedBody := http.MaxBytesHandler(next, maxHTTPBodyBytes)
	writer := connect.NewErrorWriter()
	reject := func(response http.ResponseWriter, request *http.Request, reason string, code connect.Code, message string) {
		telemetry.ObserveAdmissionRejection(reason)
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
		ctx, cancel := context.WithTimeout(request.Context(), limits.requestTimeout)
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
		if draining.Load() || fenced() {
			http.Error(response, "database is not ready", http.StatusServiceUnavailable)
			return
		}
		response.WriteHeader(http.StatusNoContent)
	})
}
