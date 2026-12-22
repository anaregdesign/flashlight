package config

import (
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	hitch "github.com/anaregdesign/hitch/sdk"
)

const (
	listenerCommands = "Server, project, manage, rebuild"
	productPrefix    = "FLASHLIGHT_"
	hitchCommands    = "Server, hosting, init, project, manage, rebuild"
	dataCommands     = "Server, hosting, init, project, rebuild"
)

// Every setting read by a Flashlight command is declared here. The command
// loaders share these declarations with the generated configuration reference.
var (
	// Namespace selection and Hitch connection.
	namespaceNames = declare(variable[[]string]{
		name: "FLASHLIGHT_NAMESPACES", meaning: "Distinct initialized Namespace names",
		scope: "Server, hosting, project", rule: required, parse: parseNamespaces,
		format: "nonempty JSON array of logical Namespace names", example: `["blog","sns"]`,
	})
	namespaceSetting = declare(variable[string]{
		name: "FLASHLIGHT_NAMESPACE", meaning: "Logical Namespace for a single target",
		scope: "init, manage, rebuild", rule: required, parse: func(name string) (string, error) { _, err := keyspaceName(name); return name, err },
		format: "ASCII [a-z][a-z0-9-]*, 1 to 53 bytes", example: "blog",
	})
	hitchMode = declare(variable[HitchMode]{
		name: "FLASHLIGHT_HITCH_MODE", meaning: "Hitch connection mode",
		scope: hitchCommands, rule: required, parse: parseHitchMode,
		format: "direct or gateway", example: "direct",
	})
	hitchSeeds = declare(variable[[]hitch.SeedStore]{
		name: "FLASHLIGHT_HITCH_SEEDS", meaning: "Three distinct Hitch Catalog voter IDs and origins",
		scope: hitchCommands, rule: inDirect, parse: seedStores,
		format: "comma-separated id=https://host:port", example: "1=https://a:8443,2=https://b:8443,3=https://c:8443",
	})
	hitchEndpoint = declare(variable[string]{
		name: "FLASHLIGHT_HITCH_ENDPOINT", meaning: "Hitch Gateway origin",
		scope: hitchCommands, rule: inGateway, parse: gatewayOrigin,
		format: "HTTPS origin", example: "https://gateway:8443",
	})
	hitchCA = declare(variable[string]{
		name: "FLASHLIGHT_HITCH_CA_FILE", meaning: "CA bundle for the selected Hitch servers",
		scope: hitchCommands, rule: required, parse: nonempty,
		format: "PEM file path", example: "/hitch/ca.pem",
	})
	hitchCert = declare(variable[string]{
		name: "FLASHLIGHT_HITCH_CERT_FILE", meaning: "Hitch data client certificate chain, forbidden for manage",
		scope: dataCommands, rule: required, parse: nonempty,
		format: "PEM file path", example: "/hitch/client.pem",
	})
	hitchKey = declare(variable[string]{
		name: "FLASHLIGHT_HITCH_KEY_FILE", meaning: "Hitch data client private key, forbidden for manage",
		scope: dataCommands, rule: required, parse: nonempty, sensitive: true,
		format: "PEM file path", example: "/hitch/client.key",
	})
	operatorCert = declare(variable[string]{
		name: "FLASHLIGHT_HITCH_OPERATOR_CERT_FILE", meaning: "Hitch operator certificate chain, forbidden for data clients",
		scope: "manage", rule: required, parse: nonempty,
		format: "PEM file path", example: "/hitch/operator.pem",
	})
	operatorKey = declare(variable[string]{
		name: "FLASHLIGHT_HITCH_OPERATOR_KEY_FILE", meaning: "Hitch operator private key, forbidden for data clients",
		scope: "manage", rule: required, parse: nonempty, sensitive: true,
		format: "PEM file path", example: "/hitch/operator.key",
	})
	hitchTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HITCH_OPERATION_TIMEOUT", meaning: "Deadline for each Hitch operation or subscription opening attempt",
		scope: hitchCommands, rule: optional, parse: duration, fallback: ptr(10 * time.Second),
		format: "positive Go duration", example: "5s",
	})
	indexes = declare(variable[[]document.IndexDefinition]{
		name: "FLASHLIGHT_INDEXES", meaning: "Secondary index definitions installed at Keyspace initialization",
		scope: "init", rule: optional, parse: jsonArray[document.IndexDefinition],
		format: "JSON array of index definitions", example: `[{"collection":"orders","name":"by_status","fields":[{"path":["status"],"type":"string"}]}]`,
	})
	ttlCollections = declare(variable[[]string]{
		name: "FLASHLIGHT_TTL_COLLECTIONS", meaning: "Immutable opt-in collections for Document TTL",
		scope: "init", rule: optional, parse: parseTTL,
		format: "JSON array of distinct collection names", example: `["sessions"]`,
	})
	changes = declare(variable[*document.ChangeFeed]{
		name: "FLASHLIGHT_CHANGES", meaning: "Immutable change feed for selected collections",
		scope: "init, manage", rule: requirement("required for manage, optional for init"), parse: parseFeed,
		format: "JSON object", example: `{"topic":"events","partitions":4,"collections":["orders"]}`,
	})

	// Server listener and inbound authentication.
	listenAddr = declare(variable[string]{
		name: "FLASHLIGHT_LISTEN_ADDR", meaning: "HTTPS listener address with mandatory mTLS",
		scope: "Server", rule: optional, parse: parseListenAddr, fallback: ptr("127.0.0.1:8080"),
		format: "host:port (1–65535)", example: "127.0.0.1:8080",
	})
	tlsCertFile = declare(variable[string]{
		name: "FLASHLIGHT_TLS_CERT_FILE", meaning: "Server certificate chain for enabled listeners",
		scope: listenerCommands, rule: required, parse: nonempty,
		format: "PEM file path", example: "/tls/server.pem",
	})
	tlsKeyFile = declare(variable[string]{
		name: "FLASHLIGHT_TLS_KEY_FILE", meaning: "Server private key for enabled listeners",
		scope: listenerCommands, rule: required, parse: nonempty, sensitive: true,
		format: "PEM file path", example: "/tls/server.key",
	})
	tlsClientCAFile = declare(variable[string]{
		name: "FLASHLIGHT_TLS_CLIENT_CA_FILE", meaning: "Client CA bundle for enabled listeners",
		scope: listenerCommands + ", hosting", rule: required, parse: nonempty,
		format: "PEM file path", example: "/tls/clients.pem",
	})
	tlsDocumentURIs = declare(variable[[]string]{
		name: "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS", meaning: "Nonempty grant list of exact Document client URI SANs",
		scope: "Server, hosting", rule: required, parse: jsonArray[string],
		format: "JSON array of URIs", example: `["spiffe://apps/api"]`,
	})
	tlsMetricsURIs = declare(variable[[]string]{
		name: "FLASHLIGHT_TLS_METRICS_CLIENT_URIS", meaning: "Metrics client URI SANs for enabled listeners, deny all if omitted",
		scope: listenerCommands + ", hosting", rule: optional, parse: jsonArray[string],
		format: "JSON array of URIs", example: `["spiffe://apps/metrics"]`,
	})
	tlsProbeURIs = declare(variable[[]string]{
		name: "FLASHLIGHT_TLS_PROBE_CLIENT_URIS", meaning: "Exact certificate URI SANs authorized only for health probes",
		scope: "Server, hosting", rule: optional, parse: jsonArray[string],
		format: "JSON array of URIs", example: `["spiffe://apps/probe"]`,
	})
	changeGroups = declare(variable[[]httpserver.ChangeBinding]{
		name: "FLASHLIGHT_TLS_CHANGE_GROUPS", meaning: "Change Group assignments for verified Document client URI SANs",
		scope: "Server, hosting", rule: optional, parse: jsonArray[httpserver.ChangeBinding],
		format: "JSON array of bindings", example: `[{"uri":"spiffe://apps/api","group":"billing"}]`,
	})

	// HTTP limits and deadlines.
	readHeaderTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT", meaning: "Time to read headers, capped by the read timeout",
		scope: "Server", rule: optional, parse: duration, fallback: ptr(5 * time.Second),
		format: "positive Go duration", example: "750ms",
	})
	readTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_READ_TIMEOUT", meaning: "Time to read an HTTP request including the body",
		scope: "Server", rule: optional, parse: duration, fallback: ptr(15 * time.Second),
		format: "positive Go duration", example: "10s",
	})
	writeTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_WRITE_TIMEOUT", meaning: "Deadline for each stream write and flush. Also sets the unary HTTP write deadline on the standalone Server only",
		scope: "Server, hosting", rule: optional, parse: duration, fallback: ptr(direct.DefaultWriteTimeout),
		format: "positive Go duration", example: "20s",
	})
	idleTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_IDLE_TIMEOUT", meaning: "Idle keep-alive timeout",
		scope: "Server", rule: optional, parse: duration, fallback: ptr(60 * time.Second),
		format: "positive Go duration", example: "30s",
	})
	requestTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_REQUEST_TIMEOUT", meaning: "Deadline for each admitted unary Document request",
		scope: "Server, hosting", rule: optional, parse: duration, fallback: ptr(direct.DefaultRequestTimeout),
		format: "positive Go duration", example: "5s",
	})
	shutdownTimeout = declare(variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT", meaning: "Grace period for admitted requests during drain",
		scope: "Server", rule: optional, parse: duration, fallback: ptr(10 * time.Second),
		format: "positive Go duration", example: "15s",
	})
	maxInFlight = declare(variable[int]{
		name: "FLASHLIGHT_HTTP_MAX_IN_FLIGHT", meaning: "Concurrency limit for each of the separate unary and watch pools",
		scope: "Server, hosting", rule: optional, parse: count(math.MaxInt), fallback: ptr(direct.DefaultMaxInFlight),
		format: "positive decimal integer", example: "16",
	})
	maxHeaderBytes = declare(variable[int]{
		name: "FLASHLIGHT_HTTP_MAX_HEADER_BYTES", meaning: "Request line and header limit in bytes",
		scope: "Server", rule: optional, parse: count(math.MaxInt32), fallback: ptr(http.DefaultMaxHeaderBytes),
		format: "decimal integer 1–2147483647", example: "8192",
	})

	// Readiness probe.
	probeURL = declare(variable[*url.URL]{
		name: "FLASHLIGHT_PROBE_URL", meaning: "Readiness endpoint",
		scope: "probe", rule: required, parse: readinessURL,
		format: "HTTPS URL ending in /readyz", example: "https://server:8080/readyz",
	})
	probeCAFile = declare(variable[string]{
		name: "FLASHLIGHT_PROBE_CA_FILE", meaning: "CA bundle for verifying the Server certificate",
		scope: "probe", rule: required, parse: nonempty,
		format: "PEM file path", example: "/probe/ca.pem",
	})
	probeCertFile = declare(variable[string]{
		name: "FLASHLIGHT_PROBE_CERT_FILE", meaning: "Probe client certificate chain",
		scope: "probe", rule: required, parse: nonempty,
		format: "PEM file path", example: "/probe/client.pem",
	})
	probeKeyFile = declare(variable[string]{
		name: "FLASHLIGHT_PROBE_KEY_FILE", meaning: "Probe client private key",
		scope: "probe", rule: required, parse: nonempty, sensitive: true,
		format: "PEM file path", example: "/probe/client.key",
	})

	// Projection assignment and external subscriptions.
	workerConsumer = declare(variable[string]{
		name: "FLASHLIGHT_PROJECTION_CONSUMER", meaning: "Unique consumer name for this worker",
		scope: "project", rule: required, parse: parseConsumer,
		format: "messaging name", example: "worker-1",
	})
	workerPartition = declare(variable[int]{
		name: "FLASHLIGHT_PROJECTION_PARTITION", meaning: "Zero-based partition, forbidden when a principal is set",
		scope: "project (static)", rule: required, parse: parsePartition,
		format: "decimal integer 0–131071", example: "0",
	})
	workerPrincipal = declare(variable[string]{
		name: "FLASHLIGHT_PROJECTION_PRINCIPAL", meaning: "Worker principal ID for managed projection assignments",
		scope: "project, manage", rule: requirement("required for managed assignments"), parse: parsePrincipal,
		format: "Hitch principal ID", example: "projector",
	})
	workerRoster = declare(variable[[]string]{
		name: "FLASHLIGHT_PROJECTION_WORKERS", meaning: "Explicit worker roster for one-shot assignment, empty array parks the Group",
		scope: "manage", rule: requirement("roster or selector for assignment"), parse: jsonArray[string],
		format: "JSON array of distinct names within the 1 MiB Hitch roster budget", example: `["worker-1","worker-2"]`,
	})
	workerSelector = declare(variable[string]{
		name: "FLASHLIGHT_PROJECTION_SELECTOR", meaning: "Pod label selector for continuous reconciliation",
		scope: "manage", rule: requirement("roster or selector for assignment"), parse: nonempty,
		format: "Kubernetes label selector", example: "app=projector",
	})
	externalGroups = declare(variable[[]management.ExternalGroup]{
		name: "FLASHLIGHT_SUBSCRIPTIONS", meaning: "External Groups to create once",
		scope: "manage", rule: requirement("nonempty without assignment"), parse: jsonArray[management.ExternalGroup],
		format: "JSON array of subscription policies", example: `[{"group":"billing","principal":"reader","retention":"replay","start":"earliest"}]`,
	})

	// Background metrics, load control and resumable rebuilds.
	backgroundAddr = declare(variable[string]{
		name: "FLASHLIGHT_METRICS_LISTEN_ADDR", meaning: "Private background mTLS metrics listener",
		scope: "project, manage, rebuild", rule: optional, parse: localMetrics,
		format: "numeric loopback IP and nonzero port", example: "127.0.0.1:9101",
	})
	outputFile = declare(variable[string]{
		name: "FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE", meaning: "Destination for Server Apply p95 samples",
		scope: "Server, hosting", rule: optional, parse: absoluteFile,
		format: "absolute file path", example: "/run/flashlight/apply.json",
	})
	parallel = declare(variable[int]{
		name: "FLASHLIGHT_PROJECTION_CONCURRENCY", meaning: "Maximum simultaneous reconciliation attempts",
		scope: "project, rebuild", rule: optional, parse: count(4), fallback: ptr(governor.DefaultConfig().Concurrency),
		format: "decimal integer 1–4", example: "2",
	})
	batchKeys = declare(variable[int]{
		name: "FLASHLIGHT_PROJECTION_BATCH_KEYS", meaning: "Maximum distinct keys per reconciliation attempt",
		scope: "project, rebuild", rule: optional, parse: count(16), fallback: ptr(governor.DefaultConfig().BatchKeys),
		format: "decimal integer 1–16", example: "8",
	})
	workMiB = declare(variable[int]{
		name: "FLASHLIGHT_PROJECTION_WORK_MIB", meaning: "Encoded work budget in MiB, at least 4 plus batch keys",
		scope: "project, rebuild", rule: optional, parse: count(80), fallback: ptr(governor.DefaultConfig().WorkMiB),
		format: "decimal integer up to 80", example: "24",
	})
	minInterval = declare(variable[time.Duration]{
		name: "FLASHLIGHT_PROJECTION_MIN_INTERVAL", meaning: "Minimum spacing between reconciliation attempts",
		scope: "project, rebuild", rule: optional, parse: time.ParseDuration, fallback: ptr(governor.DefaultConfig().MinInterval),
		format: "Go duration 0s–1s", example: "5ms",
	})
	sampleFile = declare(variable[string]{
		name: "FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE", meaning: "Trusted foreground Apply p95 sample source",
		scope: "project, rebuild", rule: requirement("required with Apply budget"), parse: absoluteFile,
		format: "absolute file path", example: "/run/flashlight/apply.json",
	})
	applyBudget = declare(variable[time.Duration]{
		name: "FLASHLIGHT_PROJECTION_APPLY_BUDGET", meaning: "Foreground Apply p95 threshold",
		scope: "project, rebuild", rule: requirement("required with sample source"), parse: duration,
		format: "Go duration 1us–1m in whole microseconds", example: "20ms",
	})
	runID = declare(variable[string]{
		name: "FLASHLIGHT_REBUILD_RUN_ID", meaning: "Unique ID for the quiescent repair window",
		scope: "rebuild", rule: requirement("required with checkpoint"), parse: nonempty,
		format: "messaging name", example: "orders-01",
	})
	checkpoint = declare(variable[string]{
		name: "FLASHLIGHT_REBUILD_CHECKPOINT_FILE", meaning: "Private progress file for a resumable rebuild",
		scope: "rebuild", rule: requirement("required with run ID or resume"), parse: absoluteFile,
		format: "absolute file path", example: "/repair/checkpoint",
	})
	resume = declare(variable[bool]{
		name: "FLASHLIGHT_REBUILD_RESUME", meaning: "Resume a repair within the same quiescent window",
		scope: "rebuild", rule: optional, parse: parseResume, fallback: ptr(false),
		format: "true or false", example: "true",
	})
)
