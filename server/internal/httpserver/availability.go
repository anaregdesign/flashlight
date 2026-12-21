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

// PoolObserver binds an admission pool once and returns its rejection observer.
type PoolObserver func(name string, capacity int, occupied func() int) func(reason string)

type admissionPool struct {
	slots    chan struct{}
	rejected func(string)
}

func limitRPCRequests(lifetime context.Context, next http.Handler, observePool PoolObserver, config Config, draining *atomic.Bool) http.Handler {
	// Saturating the long-lived pool must not prevent a unary ACK.
	newPool := func(name string) admissionPool {
		slots := make(chan struct{}, config.MaxInFlight)
		p := admissionPool{slots: slots}
		if observePool != nil {
			p.rejected = observePool(name, cap(slots), func() int { return len(slots) })
		}
		return p
	}
	unary, watches := newPool("unary"), newPool("watch")
	maxHTTPBodyBytes := config.MaxMessageBytes + httpFramingAllowance
	boundedBody := http.MaxBytesHandler(next, maxHTTPBodyBytes)
	writer := connect.NewErrorWriter()
	reject := func(pool admissionPool, response http.ResponseWriter, request *http.Request, reason string, code connect.Code, message string) {
		if pool.rejected != nil {
			pool.rejected(reason)
		}
		closeEarlyHTTP1(response, request)
		_ = writer.Write(response, request, connect.NewError(code, errors.New(message)))
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		admitted := unary
		isWatch := request.URL.Path == pbconnect.DocumentServiceWatchChangesProcedure
		if isWatch {
			admitted = watches
		}
		if draining.Load() {
			reject(admitted, response, request, "draining", connect.CodeUnavailable, "server is draining")
			return
		}
		if request.ContentLength > maxHTTPBodyBytes {
			reject(admitted, response, request, "body_limit", connect.CodeResourceExhausted, "request body is too large")
			return
		}
		select {
		case admitted.slots <- struct{}{}:
			defer func() { <-admitted.slots }()
		default:
			reject(admitted, response, request, "overloaded", connect.CodeResourceExhausted, "too many requests in progress")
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
			response.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		response.WriteHeader(http.StatusNoContent)
	})
}
