package httpserver

import (
	"net/http"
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
