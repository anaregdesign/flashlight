package config

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// The schema declares the environment variables read by the Flashlight commands.
// Docker mirrors the native HTTP defaults; it does not provision Hitch.
var (
	databaseNames = variable[[]string]{name: "FLASHLIGHT_DATABASES", meaning: "registered databases", parse: parseDatabases, required: true}
	hitchKeyspace = variable[string]{
		name: "FLASHLIGHT_DATABASE", meaning: "dedicated Hitch keyspace", parse: keyspaceName, required: true,
	}
	hitchMode = variable[HitchMode]{
		name: "FLASHLIGHT_HITCH_MODE", meaning: "direct or gateway", parse: parseHitchMode, required: true,
	}
	hitchEndpoint = variable[string]{
		name: "FLASHLIGHT_HITCH_ENDPOINT", meaning: "Hitch Gateway HTTPS origin", parse: gatewayOrigin, required: true,
	}
	hitchSeeds = variable[[]hitch.SeedStore]{
		name: "FLASHLIGHT_HITCH_SEEDS", meaning: "three comma-separated id=https://host:port Catalog voters", parse: seedStores, required: true,
	}
	hitchCA = variable[string]{
		name: "FLASHLIGHT_HITCH_CA_FILE", meaning: "Hitch server CA bundle PEM path", parse: nonempty, required: true,
	}
	hitchCert = variable[string]{
		name: "FLASHLIGHT_HITCH_CERT_FILE", meaning: "Hitch data client certificate chain PEM path", parse: nonempty, required: true,
	}
	hitchKey = variable[string]{
		name: "FLASHLIGHT_HITCH_KEY_FILE", meaning: "Hitch data client private key PEM path", parse: nonempty, required: true,
	}
	hitchTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HITCH_OPERATION_TIMEOUT", meaning: "timeout of each Hitch SDK operation", parse: duration, fallback: 10 * time.Second,
	}
	indexes = variable[[]document.IndexDefinition]{
		name: "FLASHLIGHT_INDEXES", meaning: "index definitions installed at keyspace initialization", parse: jsonArray[document.IndexDefinition],
	}
	listenAddr = variable[string]{
		name: "FLASHLIGHT_LISTEN_ADDR", meaning: "numeric loopback or TLS listener host and port", parse: nonempty, fallback: "127.0.0.1:8080",
	}
	tlsCertFile = variable[string]{
		name: "FLASHLIGHT_TLS_CERT_FILE", meaning: "server TLS certificate PEM path", parse: nonempty,
	}
	tlsKeyFile = variable[string]{
		name: "FLASHLIGHT_TLS_KEY_FILE", meaning: "server TLS private key PEM path", parse: nonempty,
	}
	tlsClientCAFile = variable[string]{
		name: "FLASHLIGHT_TLS_CLIENT_CA_FILE", meaning: "PEM CA bundle for verifying client certificates", parse: nonempty,
	}
	tlsDocumentURIs = variable[[]string]{
		name: "FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS", meaning: "exact certificate URI SANs authorized for the Document API", parse: jsonArray[string],
	}
	tlsMetricsURIs = variable[[]string]{
		name: "FLASHLIGHT_TLS_METRICS_CLIENT_URIS", meaning: "exact certificate URI SANs authorized for metrics", parse: jsonArray[string],
	}
	tlsProbeURIs = variable[[]string]{
		name: "FLASHLIGHT_TLS_PROBE_CLIENT_URIS", meaning: "exact certificate URI SANs authorized only for health probes", parse: jsonArray[string],
	}
	readHeaderTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT", meaning: "time to read request headers, capped by the read timeout", parse: duration, fallback: 5 * time.Second,
	}
	readTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_READ_TIMEOUT", meaning: "time to read an HTTP request including its body", parse: duration, fallback: 15 * time.Second,
	}
	writeTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_WRITE_TIMEOUT", meaning: "time allowed for a unary response or each streaming write and flush", parse: duration, fallback: 30 * time.Second,
	}
	idleTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_IDLE_TIMEOUT", meaning: "idle HTTP keep-alive timeout", parse: duration, fallback: 60 * time.Second,
	}
	requestTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_REQUEST_TIMEOUT", meaning: "time allowed for an admitted unary Document request", parse: duration, fallback: 20 * time.Second,
	}
	shutdownTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT", meaning: "grace period for admitted requests during drain", parse: duration, fallback: 10 * time.Second,
	}
	maxInFlight = variable[int]{
		name: "FLASHLIGHT_HTTP_MAX_IN_FLIGHT", meaning: "maximum concurrency in each of the separate unary and watch pools", parse: count(math.MaxInt), fallback: 32,
	}
	maxHeaderBytes = variable[int]{
		name: "FLASHLIGHT_HTTP_MAX_HEADER_BYTES", meaning: "HTTP request headers and request line limit in bytes", parse: count(math.MaxInt32), fallback: http.DefaultMaxHeaderBytes,
	}
	probeURL = variable[*url.URL]{
		name: "FLASHLIGHT_PROBE_URL", meaning: "HTTPS readiness URL ending in /readyz", parse: readinessURL, required: true,
	}
	probeCAFile = variable[string]{
		name: "FLASHLIGHT_PROBE_CA_FILE", meaning: "PEM CA bundle for verifying the server certificate", parse: nonempty, required: true,
	}
	probeCertFile = variable[string]{
		name: "FLASHLIGHT_PROBE_CERT_FILE", meaning: "probe client certificate PEM path", parse: nonempty, required: true,
	}
	probeKeyFile = variable[string]{
		name: "FLASHLIGHT_PROBE_KEY_FILE", meaning: "probe client private key PEM path", parse: nonempty, required: true,
	}
)

type Database struct {
	Mode             HitchMode
	Endpoint         string
	Keyspace         string
	Seeds            []hitch.SeedStore
	CAFile           string
	CertificateFile  string
	KeyFile          string
	OperationTimeout time.Duration
}

func (env *environment) database() Database {
	settings := env.connection(hitchCert, hitchKey)
	settings.Keyspace = read(env, hitchKeyspace)
	return settings
}

func (env *environment) connection(cert, key variable[string]) Database {
	settings := Database{Mode: read(env, hitchMode)}
	switch settings.Mode {
	case Direct:
		settings.Seeds = read(env, hitchSeeds)
		env.reject(hitchEndpoint.name, "Direct mode")
	case Gateway:
		settings.Endpoint = read(env, hitchEndpoint)
		env.reject(hitchSeeds.name, "Gateway mode")
	}
	settings.CAFile = read(env, hitchCA)
	settings.CertificateFile = read(env, cert)
	settings.KeyFile = read(env, key)
	if cert.name == operatorCert.name {
		env.reject(hitchCert.name, "a management process")
		env.reject(hitchKey.name, "a management process")
	} else {
		env.reject(operatorCert.name, "a data client")
		env.reject(operatorKey.name, "a data client")
	}
	settings.OperationTimeout = read(env, hitchTimeout)
	return settings
}

func (env *environment) reject(name, scope string) {
	if _, set := env.lookup(name); set && env.err == nil {
		env.err = fmt.Errorf("%s must be unset in %s", name, scope)
	}
}

type Server struct {
	ApplyLatencyOutput string
	Databases          []string
	Database           Database
	HTTP               httpserver.Config
}

func LoadServer(lookup Lookup) (Server, error) {
	env := environment{lookup: lookup}
	settings := Server{
		ApplyLatencyOutput: read(&env, outputFile),
		Databases:          read(&env, databaseNames), Database: env.connection(hitchCert, hitchKey),
		HTTP: httpserver.Config{
			Address:            read(&env, listenAddr),
			TLSCertFile:        read(&env, tlsCertFile),
			TLSKeyFile:         read(&env, tlsKeyFile),
			ClientCAFile:       read(&env, tlsClientCAFile),
			DocumentClientURIs: read(&env, tlsDocumentURIs),
			MetricsClientURIs:  read(&env, tlsMetricsURIs),
			ProbeClientURIs:    read(&env, tlsProbeURIs),
			ChangeGroups:       read(&env, changeGroups),
			ReadHeaderTimeout:  read(&env, readHeaderTimeout),
			ReadTimeout:        read(&env, readTimeout),
			WriteTimeout:       read(&env, writeTimeout),
			IdleTimeout:        read(&env, idleTimeout),
			RequestTimeout:     read(&env, requestTimeout),
			ShutdownTimeout:    read(&env, shutdownTimeout),
			MaxInFlight:        read(&env, maxInFlight),
			MaxHeaderBytes:     read(&env, maxHeaderBytes),
		},
	}
	if env.err != nil {
		return Server{}, env.err
	}
	return settings, nil
}

func LoadInitializer(lookup Lookup) (Database, []document.IndexDefinition, *document.ChangeFeed, error) {
	env := environment{lookup: lookup}
	settings := env.database()
	definitions := read(&env, indexes)
	feed := read(&env, changes)
	return settings, definitions, feed, env.err
}

// LoadProbe reads the settings needed to check Server readiness with mTLS.
func LoadProbe(lookup Lookup) (httpserver.ProbeConfig, error) {
	env := environment{lookup: lookup}
	settings := httpserver.ProbeConfig{
		URL:      read(&env, probeURL),
		CAFile:   read(&env, probeCAFile),
		CertFile: read(&env, probeCertFile),
		KeyFile:  read(&env, probeKeyFile),
	}
	return settings, env.err
}
