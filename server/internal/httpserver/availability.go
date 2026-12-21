package httpserver

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"
)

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
