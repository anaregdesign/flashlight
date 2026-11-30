package provider

import "github.com/anaregdesign/flashlight/server/internal/metrics"

// NewMetrics constructs the metrics registry and instruments.
func NewMetrics() *metrics.Metrics {
	return metrics.New()
}
