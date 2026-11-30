package metrics

import "github.com/prometheus/client_golang/prometheus"

type queryMetrics struct {
	entries   prometheus.Counter
	documents prometheus.Counter
	bytes     prometheus.Counter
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
		bytes: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "flashlight_query_document_bytes_read_total",
			Help: "Encoded document bytes delivered by Tarp to the Query document codec before decoding or projection.",
		}),
	}
	registry.MustRegister(m.entries, m.documents, m.bytes)
	return m
}

func (m *Metrics) ObserveQueryWork(entries, documents, bytes int) {
	m.query.entries.Add(float64(entries))
	m.query.documents.Add(float64(documents))
	m.query.bytes.Add(float64(bytes))
}
