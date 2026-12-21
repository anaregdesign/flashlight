package direct

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct/internal/metrics"
)

// Allow transport framing in addition to the encoded RPC message.
const httpFramingAllowance = 64 << 10

// Limits apply to the HTTP handler. Zero selects the default for that field.
type Limits struct {
	MaxInFlight    int
	RequestTimeout time.Duration
	WriteTimeout   time.Duration
}

const (
	DefaultMaxInFlight    = 32
	DefaultRequestTimeout = 20 * time.Second
	DefaultWriteTimeout   = 30 * time.Second
)

func (l *Limits) defaults() error {
	if l.MaxInFlight < 0 || l.RequestTimeout < 0 || l.WriteTimeout < 0 {
		return errors.New("negative Document admission limit")
	}
	if l.MaxInFlight == 0 {
		l.MaxInFlight = DefaultMaxInFlight
	}
	if l.RequestTimeout == 0 {
		l.RequestTimeout = DefaultRequestTimeout
	}
	if l.WriteTimeout == 0 {
		l.WriteTimeout = DefaultWriteTimeout
	}
	return nil
}

type admissionPool struct {
	slots    chan struct{}
	rejected func(reason string)
}

// The runtime owns both pools. Constructing another handler cannot multiply
// its capacity. Drain and acquiring a slot share one linearization point.
type admission struct {
	limits         Limits
	mu             sync.Mutex
	unary, watches admissionPool
	lifetime       context.Context
	drain          context.CancelFunc
}

func newAdmission(limits Limits, telemetry *metrics.Metrics) *admission {
	newPool := func(name string) admissionPool {
		slots := make(chan struct{}, limits.MaxInFlight)
		rejected := telemetry.ObserveAdmissionPool(name, cap(slots), func() int { return len(slots) })
		return admissionPool{slots, rejected}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &admission{limits: limits, unary: newPool("unary"), watches: newPool("watch"), lifetime: ctx, drain: cancel}
}

func (a *admission) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.drain()
}

const maxHTTPBodyBytes = MaxMessageBytes + httpFramingAllowance

func (a *admission) handler(next http.Handler) http.Handler {
	config := a.limits
	boundedBody := http.MaxBytesHandler(next, maxHTTPBodyBytes)
	writer := connect.NewErrorWriter()
	reject := func(pool admissionPool, response http.ResponseWriter, request *http.Request, reason string, code connect.Code, message string) {
		pool.rejected(reason)
		closeEarlyHTTP1(response, request)
		_ = writer.Write(response, request, connect.NewError(code, errors.New(message)))
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		admitted := a.unary
		isWatch := request.URL.Path == pbconnect.DocumentServiceWatchChangesProcedure
		if isWatch {
			admitted = a.watches
		}
		a.mu.Lock()
		if a.lifetime.Err() != nil {
			a.mu.Unlock()
			reject(admitted, response, request, "draining", connect.CodeUnavailable, "server is draining")
			return
		}
		if request.ContentLength > maxHTTPBodyBytes {
			a.mu.Unlock()
			reject(admitted, response, request, "body_limit", connect.CodeResourceExhausted, "request body is too large")
			return
		}
		select {
		case admitted.slots <- struct{}{}:
			a.mu.Unlock()
			defer func() { <-admitted.slots }()
		default:
			a.mu.Unlock()
			reject(admitted, response, request, "overloaded", connect.CodeResourceExhausted, "too many requests in progress")
			return
		}
		if isWatch {
			ctx, cancel := context.WithCancel(request.Context())
			defer cancel()
			stop := context.AfterFunc(a.lifetime, cancel)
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
