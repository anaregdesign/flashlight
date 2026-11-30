package metrics

import (
	"errors"
	"syscall"

	"github.com/anaregdesign/tarp"
	"github.com/prometheus/client_golang/prometheus"
)

type storageWriteMetrics struct {
	capacityErrors *prometheus.CounterVec
}

func newStorageWriteMetrics(registry *prometheus.Registry) storageWriteMetrics {
	capacityErrors := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "flashlight_storage_write_capacity_errors_total",
		Help: "Tarp write attempts that reported a storage capacity error, by reason.",
	}, []string{"reason"})
	for _, reason := range []string{"filesystem_full", "quota", "reserve"} {
		capacityErrors.WithLabelValues(reason)
	}
	registry.MustRegister(capacityErrors)
	return storageWriteMetrics{capacityErrors: capacityErrors}
}

func (m *Metrics) ObserveStorageWriteError(err error) {
	switch {
	case errors.Is(err, syscall.ENOSPC):
		m.storageWrite.capacityErrors.WithLabelValues("filesystem_full").Inc()
	case errors.Is(err, syscall.EDQUOT):
		m.storageWrite.capacityErrors.WithLabelValues("quota").Inc()
	case errors.Is(err, tarp.ErrNoSpace):
		m.storageWrite.capacityErrors.WithLabelValues("reserve").Inc()
	}
}
