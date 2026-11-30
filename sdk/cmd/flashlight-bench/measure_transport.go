package main

import (
	"io"
	"net/http"
	"path"
	"sync/atomic"

	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
)

type responseByteTransport struct {
	*http.Transport
	counters map[string]*atomic.Uint64
}

func newResponseByteTransport(transport *http.Transport) *responseByteTransport {
	counters := make(map[string]*atomic.Uint64)
	for _, procedure := range []string{
		flashlightv1connect.DocumentServiceApplyProcedure,
		flashlightv1connect.DocumentServiceBatchGetProcedure,
		flashlightv1connect.DocumentServiceGetProcedure,
		flashlightv1connect.DocumentServiceListProcedure,
		flashlightv1connect.DocumentServiceQueryProcedure,
	} {
		counters[procedure] = new(atomic.Uint64)
	}
	return &responseByteTransport{Transport: transport, counters: counters}
}

func (t *responseByteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := t.Transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if counter := t.counters[request.URL.Path]; counter != nil {
		response.Body = &measuredResponseBody{ReadCloser: response.Body, counter: counter}
	}
	return response, nil
}

func (t *responseByteTransport) bytesSince(baseline map[string]uint64) map[string]uint64 {
	result := make(map[string]uint64)
	for procedure, counter := range t.counters {
		method := path.Base(procedure)
		if n := counter.Load() - baseline[method]; n != 0 {
			result[method] = n
		}
	}
	return result
}

type measuredResponseBody struct {
	io.ReadCloser
	counter *atomic.Uint64
}

func (b *measuredResponseBody) Read(dst []byte) (int, error) {
	n, err := b.ReadCloser.Read(dst)
	if n > 0 {
		b.counter.Add(uint64(n))
	}
	return n, err
}
