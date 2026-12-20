package httpserver

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
)

// Allow transport framing in addition to the encoded RPC message.
const httpFramingAllowance = 64 << 10

func limitRPCRequests(lifetime context.Context, next http.Handler, observeRejection func(string), config Config, draining *atomic.Bool) http.Handler {
	// Saturating the long-lived pool must not prevent a unary ACK.
	unary := make(chan struct{}, config.MaxInFlight)
	watches := make(chan struct{}, config.MaxInFlight)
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
		admitted := unary
		isWatch := request.URL.Path == pbconnect.DocumentServiceWatchChangesProcedure
		if isWatch {
			admitted = watches
		}
		select {
		case admitted <- struct{}{}:
			defer func() { <-admitted }()
		default:
			reject(response, request, "overloaded", connect.CodeResourceExhausted, "too many requests in progress")
			return
		}
		if isWatch {
			ctx, cancel := context.WithCancel(request.Context())
			defer cancel()
			stop := context.AfterFunc(lifetime, cancel)
			defer stop()
			w := watchResponse{ResponseWriter: response, control: http.NewResponseController(response), timeout: config.WriteTimeout, cancel: cancel}
			// A stream may remain idle for longer than the HTTP response timeout.
			// Keep the request-body read deadline and bound each write instead.
			if err := w.control.SetWriteDeadline(time.Time{}); err != nil {
				http.Error(response, "stream deadlines unavailable", http.StatusInternalServerError)
				return
			}
			boundedBody.ServeHTTP(&w, request.WithContext(ctx))
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), config.RequestTimeout)
		defer cancel()
		boundedBody.ServeHTTP(response, request.WithContext(ctx))
	})
}

// Connect flushes after each streaming message. A failed flush has no
// direct error return in http.Flusher, so cancel the upstream subscription.
type watchResponse struct {
	http.ResponseWriter
	control *http.ResponseController
	timeout time.Duration
	cancel  context.CancelFunc
}

func (w *watchResponse) Write(data []byte) (int, error) {
	if err := w.control.SetWriteDeadline(time.Now().Add(w.timeout)); err != nil {
		w.cancel()
		return 0, err
	}
	n, err := w.ResponseWriter.Write(data)
	if err != nil {
		w.cancel()
	}
	return n, err
}

func (w *watchResponse) Flush() {
	if w.control.SetWriteDeadline(time.Now().Add(w.timeout)) != nil ||
		w.control.Flush() != nil || w.control.SetWriteDeadline(time.Time{}) != nil {
		w.cancel()
	}
}

// A rejected HTTP/1 request can have an unread body. Closing the connection
// allows net/http to send the response without waiting to drain that body.
func closeEarlyHTTP1(response http.ResponseWriter, request *http.Request) {
	if request.ProtoMajor == 1 {
		response.Header().Set("Connection", "close")
		_ = http.NewResponseController(response).SetReadDeadline(time.Now())
	}
}

func readiness(ready func(context.Context) bool, draining *atomic.Bool) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Cache-Control", "no-store")
		if draining.Load() || (ready != nil && !ready(request.Context())) || draining.Load() {
			http.Error(response, "database is not ready", http.StatusServiceUnavailable)
			return
		}
		response.WriteHeader(http.StatusNoContent)
	})
}
