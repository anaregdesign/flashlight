package metrics

import "github.com/prometheus/client_golang/prometheus"

type queryMetrics struct {
	entries   prometheus.Counter
	documents prometheus.Counter
}

func newQueryMetrics(registry prometheus.Registerer) queryMetrics {
	m := queryMetrics{
		entries: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "flashlight_query_index_entries_examined_total",
			Help: "Secondary index entries examined by Query, including lookahead.",
		}),
		documents: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "flashlight_query_documents_read_total",
			Help: "Document read attempts during Query.",
		}),
	}
	registry.MustRegister(m.entries, m.documents)
	return m
}

func (m *Metrics) ObserveQueryWork(entries, documents int) {
	m.query.entries.Add(float64(entries))
	m.query.documents.Add(float64(documents))
}
