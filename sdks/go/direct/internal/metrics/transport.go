package metrics

import (
	"net/http"
	"time"

	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/prometheus/client_golang/prometheus"
)

var documentProcedures = [...]string{
	pbconnect.DocumentServiceGetProcedure,
	pbconnect.DocumentServiceBatchGetProcedure,
	pbconnect.DocumentServiceListProcedure,
	pbconnect.DocumentServiceQueryProcedure,
	pbconnect.DocumentServiceApplyProcedure,
	pbconnect.DocumentServiceCountProcedure,
	pbconnect.DocumentServiceWatchChangesProcedure,
	pbconnect.DocumentServiceAckChangesProcedure,
}

type transportMetrics map[string]transportObservers

type transportObservers struct {
	duration prometheus.Observer
	inFlight prometheus.Gauge
}

func newTransportMetrics(registry *prometheus.Registry) transportMetrics {
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "flashlight_http_document_duration_seconds",
		Help:    "Time spent serving admitted Document HTTP requests, including request decoding and response encoding.",
		Buckets: latencyBuckets,
	}, []string{"method"})
	inFlight := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "flashlight_http_document_in_flight",
		Help: "Admitted Document HTTP requests currently occupying a request slot, by RPC method.",
	}, []string{"method"})
	registry.MustRegister(duration, inFlight)
	observers := make(transportMetrics, len(documentProcedures))
	for _, procedure := range documentProcedures {
		method := methodName(procedure)
		observers[procedure] = transportObservers{
			duration: duration.WithLabelValues(method),
			inFlight: inFlight.WithLabelValues(method),
		}
	}
	return observers
}

// ObserveDocumentHTTP measures admitted requests around the Connect handler.
func (m *Metrics) ObserveDocumentHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		observers, known := m.transport[request.URL.Path]
		if !known {
			next.ServeHTTP(response, request)
			return
		}

		started := time.Now()
		observers.inFlight.Inc()
		defer func() {
			observers.duration.Observe(time.Since(started).Seconds())
			observers.inFlight.Dec()
		}()
		next.ServeHTTP(response, request)
	})
}
