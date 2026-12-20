package metrics

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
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
	applyLatency   *applyWindow
	listSize       prometheus.Histogram
	querySize      prometheus.Histogram
	commitDuration prometheus.Histogram
	commitOutcomes *prometheus.CounterVec
	hitchReady     prometheus.Gauge
	healthMu       sync.Mutex
	unavailable    map[string]bool
	admission      *prometheus.CounterVec
	query          queryMetrics
}

func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flashlight_rpc_requests_total",
			Help: "Completed RPC handler calls by method and Connect status code.",
		}, []string{"method", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "flashlight_rpc_duration_seconds",
			Help:    "RPC handler duration in seconds, including the lifetime of streaming calls.",
			Buckets: latencyBuckets,
		}, []string{"method"}),
		inFlight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "flashlight_rpc_in_flight",
			Help: "RPC handler calls currently in progress.",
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
		commitDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "flashlight_storage_commit_duration_seconds",
			Help:    "Time spent applying a conditional transaction through the Hitch SDK, in seconds.",
			Buckets: latencyBuckets,
		}),
		commitOutcomes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flashlight_storage_commit_outcomes_total",
			Help: "Hitch SDK Apply attempts by commit outcome.",
		}, []string{"outcome"}),
		hitchReady: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "flashlight_hitch_keyspace_ready",
			Help: "Whether all registered Hitch keyspaces passed their latest manifest check.",
		}),
		admission: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "flashlight_rpc_admission_rejections_total",
			Help: "Document requests rejected before decoding by reason.",
		}, []string{"reason"}),
	}
	m.batchGet = newBatchGetMetrics(m.registry)
	m.query = newQueryMetrics(m.registry)
	m.transport = newTransportMetrics(m.registry)
	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests, m.duration, m.inFlight, m.applyBatch, m.listSize, m.querySize,
		m.commitDuration, m.commitOutcomes, m.hitchReady, m.admission,
	)
	for _, procedure := range documentProcedures {
		method := methodName(procedure)
		m.requests.WithLabelValues(method, "ok")
		m.duration.WithLabelValues(method)
		m.inFlight.WithLabelValues(method)
	}
	for _, outcome := range []string{"committed", "not_applied", "unknown"} {
		m.commitOutcomes.WithLabelValues(outcome)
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
	return m
}

func (m *Metrics) observeCall(method string) func(error) {
	inFlight := m.inFlight.WithLabelValues(method)
	inFlight.Inc()
	started := time.Now()
	return func(err error) {
		elapsed := time.Since(started)
		if method == "Apply" && m.applyLatency != nil {
			m.applyLatency.record(elapsed)
		}
		inFlight.Dec()
		m.duration.WithLabelValues(method).Observe(elapsed.Seconds())
		code := "ok"
		if err != nil {
			code = connect.CodeOf(err).String()
		}
		m.requests.WithLabelValues(method, code).Inc()
	}
}

func (m *Metrics) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
		done := m.observeCall(methodName(request.Spec().Procedure))
		if apply, ok := request.Any().(*pb.ApplyRequest); ok {
			m.applyBatch.Observe(float64(len(apply.GetBatch())))
		}
		response, err := next(ctx, request)
		done(err)
		if err == nil {
			switch message := response.Any().(type) {
			case *pb.ListResponse:
				m.listSize.Observe(float64(len(message.GetDocuments())))
			case *pb.QueryResponse:
				m.querySize.Observe(float64(len(message.GetDocuments())))
			case *pb.BatchGetResponse:
				if batch, ok := request.Any().(*pb.BatchGetRequest); ok {
					m.batchGet.observe(batch, message)
				}
			}
		}
		return response, err
	}
}

func (m *Metrics) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (m *Metrics) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		done := m.observeCall(methodName(conn.Spec().Procedure))
		err := next(ctx, conn)
		done(err)
		return err
	}
}

func (m *Metrics) ObserveAdmissionRejection(reason string) {
	m.admission.WithLabelValues(reason).Inc()
}

func (m *Metrics) ObserveHitchCommit(duration time.Duration, outcome string) {
	m.commitDuration.Observe(duration.Seconds())
	m.commitOutcomes.WithLabelValues(outcome).Inc()
}

func (m *Metrics) ObserveHitchReady(name string, ready bool) {
	m.healthMu.Lock()
	defer m.healthMu.Unlock()
	if m.unavailable == nil {
		m.unavailable = make(map[string]bool)
	}
	if ready {
		delete(m.unavailable, name)
	} else {
		m.unavailable[name] = true
	}
	if len(m.unavailable) == 0 {
		m.hitchReady.Set(1)
	} else {
		m.hitchReady.Set(0)
	}
}

func methodName(procedure string) string {
	return strings.TrimPrefix(procedure, "/"+pbconnect.DocumentServiceName+"/")
}
