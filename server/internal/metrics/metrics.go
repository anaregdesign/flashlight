package metrics

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/tarp"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var latencyBuckets = []float64{
	0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025,
	0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
}

var pageDocumentsBuckets = []float64{0, 1, 5, 10, 25, 50, 100}

type Metrics struct {
	registry       *prometheus.Registry
	requests       *prometheus.CounterVec
	duration       *prometheus.HistogramVec
	inFlight       *prometheus.GaugeVec
	transport      transportMetrics
	batchGet       batchGetMetrics
	applyBatch     prometheus.Histogram
	listSize       prometheus.Histogram
	querySize      prometheus.Histogram
	applyWait      prometheus.Histogram
	commitDuration prometheus.Histogram
	commitRequests prometheus.Histogram
	commitOutcomes *prometheus.CounterVec
	admission      *prometheus.CounterVec
	storageWrite   storageWriteMetrics
	query          queryMetrics
	storage        storageMetrics
}

func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flashlight_rpc_requests_total",
			Help: "Completed unary RPC handler calls by method and Connect status code.",
		}, []string{"method", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "flashlight_rpc_duration_seconds",
			Help:    "Time spent handling unary RPCs after decoding, in seconds.",
			Buckets: latencyBuckets,
		}, []string{"method"}),
		inFlight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "flashlight_rpc_in_flight",
			Help: "Unary RPC handler calls currently in progress.",
		}, []string{"method"}),
		applyBatch: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_apply_batch_operations",
			Help:    "Number of operations in each decoded Apply request.",
			Buckets: []float64{0, 1, 2, 4, 8, 16, 32},
		}),
		listSize: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_list_documents_returned",
			Help:    "Number of documents in each successful List response.",
			Buckets: pageDocumentsBuckets,
		}),
		querySize: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_query_documents_returned",
			Help:    "Number of documents in each successful Query response.",
			Buckets: pageDocumentsBuckets,
		}),
		applyWait: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_storage_apply_lock_wait_seconds",
			Help:    "Time spent acquiring the store lock for Apply, in seconds.",
			Buckets: latencyBuckets,
		}),
		commitDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_storage_commit_duration_seconds",
			Help:    "Time spent applying a batch to Tarp, in seconds.",
			Buckets: latencyBuckets,
		}),
		commitRequests: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_storage_commit_requests",
			Help:    "Number of logical Apply requests submitted in each Tarp commit attempt.",
			Buckets: []float64{1, 2, 3, 4, 5, 6, 7, 8},
		}),
		commitOutcomes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flashlight_storage_commit_outcomes_total",
			Help: "Tarp batch apply attempts by commit outcome.",
		}, []string{"outcome"}),
		admission: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flashlight_rpc_admission_rejections_total",
			Help: "Document requests rejected before decoding by reason.",
		}, []string{"reason"}),
	}
	m.storageWrite = newStorageWriteMetrics(m.registry)
	m.batchGet = newBatchGetMetrics(m.registry)
	m.query = newQueryMetrics(m.registry)
	m.storage = newStorageMetrics(m.registry)
	m.transport = newTransportMetrics(m.registry)
	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests, m.duration, m.inFlight, m.applyBatch, m.listSize, m.querySize,
		m.applyWait, m.commitDuration, m.commitRequests, m.commitOutcomes, m.admission,
	)
	for _, procedure := range documentProcedures {
		method := methodName(procedure)
		m.requests.WithLabelValues(method, "ok")
		m.duration.WithLabelValues(method)
		m.inFlight.WithLabelValues(method)
	}
	for _, outcome := range []tarp.Outcome{tarp.Committed, tarp.NotApplied, tarp.Unknown} {
		m.commitOutcomes.WithLabelValues(commitOutcome(outcome))
	}
	for _, reason := range []string{"overloaded", "draining", "body_limit"} {
		m.admission.WithLabelValues(reason)
	}
	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

func (m *Metrics) Interceptor() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			method := methodName(request.Spec().Procedure)
			inFlight := m.inFlight.WithLabelValues(method)
			inFlight.Inc()
			defer inFlight.Dec()

			started := time.Now()
			if apply, ok := request.Any().(*flashlightv1.ApplyRequest); ok {
				m.applyBatch.Observe(float64(len(apply.GetBatch())))
			}
			response, err := next(ctx, request)
			m.duration.WithLabelValues(method).Observe(time.Since(started).Seconds())

			code := "ok"
			if err != nil {
				code = connect.CodeOf(err).String()
			} else {
				switch message := response.Any().(type) {
				case *flashlightv1.ListResponse:
					m.listSize.Observe(float64(len(message.GetDocuments())))
				case *flashlightv1.QueryResponse:
					m.querySize.Observe(float64(len(message.GetDocuments())))
				case *flashlightv1.BatchGetResponse:
					if batch, ok := request.Any().(*flashlightv1.BatchGetRequest); ok {
						m.batchGet.observe(batch, message)
					}
				}
			}
			m.requests.WithLabelValues(method, code).Inc()
			return response, err
		}
	})
}

func (m *Metrics) ObserveApplyWait(wait time.Duration) {
	m.applyWait.Observe(wait.Seconds())
}

func (m *Metrics) ObserveAdmissionRejection(reason string) {
	m.admission.WithLabelValues(reason).Inc()
}

func (m *Metrics) ObserveCommit(duration time.Duration, outcome tarp.Outcome, requests int) {
	m.commitDuration.Observe(duration.Seconds())
	m.commitRequests.Observe(float64(requests))
	m.commitOutcomes.WithLabelValues(commitOutcome(outcome)).Inc()
}

func commitOutcome(outcome tarp.Outcome) string {
	switch outcome {
	case tarp.Committed:
		return "committed"
	case tarp.NotApplied:
		return "not_applied"
	default:
		return "unknown"
	}
}

func methodName(procedure string) string {
	return strings.TrimPrefix(procedure, "/"+flashlightv1connect.DocumentServiceName+"/")
}
