package metrics

import (
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/prometheus/client_golang/prometheus"
)

type batchGetMetrics struct {
	requested prometheus.Counter
	duplicate prometheus.Counter
	found     prometheus.Counter
	missing   prometheus.Counter
}

func newBatchGetMetrics(registry prometheus.Registerer) batchGetMetrics {
	keys := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "flashlight_batch_get_keys_total",
		Help: "Requested, repeated, found, or missing key slots in successful BatchGet calls. Repeated keys and found or missing results are counted in request order.",
	}, []string{"kind"})
	registry.MustRegister(keys)
	return batchGetMetrics{
		requested: keys.WithLabelValues("requested"),
		duplicate: keys.WithLabelValues("duplicate"),
		found:     keys.WithLabelValues("found"),
		missing:   keys.WithLabelValues("missing"),
	}
}

func (m batchGetMetrics) observe(request *flashlightv1.BatchGetRequest, response *flashlightv1.BatchGetResponse) {
	keys := request.GetKeys()
	m.requested.Add(float64(len(keys)))
	if len(keys) > 1 {
		seen := make(map[document.Key]struct{}, len(keys))
		for _, key := range keys {
			seen[document.KeyFromProto(key)] = struct{}{}
		}
		m.duplicate.Add(float64(len(keys) - len(seen)))
	}
	found := 0
	for _, result := range response.GetResults() {
		if result.GetFound() != nil {
			found++
		}
	}
	m.found.Add(float64(found))
	m.missing.Add(float64(len(response.GetResults()) - found))
}
