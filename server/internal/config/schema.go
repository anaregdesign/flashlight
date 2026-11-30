package config

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

const mebibyte = 1 << 20

// The schema declares every environment variable read by the Flashlight binary.
// Docker supplies its own data directory and mirrors the native runtime defaults.
var (
	startupOperation = variable[Operation]{
		name: "FLASHLIGHT_OPERATION", meaning: "startup operation", parse: parseOperation, fallback: OperationServe,
	}
	dataDir = variable[string]{
		name: "FLASHLIGHT_DATA_DIR", meaning: "database directory", parse: nonempty, required: true,
	}
	backupDir = variable[string]{
		name: "FLASHLIGHT_BACKUP_DIR", meaning: "backup image directory", parse: nonempty, required: true,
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
	tlsAdminReaderURIs = variable[[]string]{
		name: "FLASHLIGHT_TLS_ADMIN_READER_CLIENT_URIS", meaning: "exact certificate URI SANs authorized to inspect the Admin API", parse: jsonArray[string],
	}
	tlsAdminOperatorURIs = variable[[]string]{
		name: "FLASHLIGHT_TLS_ADMIN_OPERATOR_CLIENT_URIS", meaning: "exact certificate URI SANs authorized to inspect and operate the Admin API", parse: jsonArray[string],
	}
	adminDir = variable[string]{
		name: "FLASHLIGHT_ADMIN_DIR", meaning: "dedicated persistent directory for Admin API job records and backup generations", parse: nonempty,
	}
	readHeaderTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT", meaning: "time to read request headers, capped by the read timeout", parse: duration, fallback: 5 * time.Second,
	}
	readTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_READ_TIMEOUT", meaning: "time to read an HTTP request including its body", parse: duration, fallback: 15 * time.Second,
	}
	writeTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_WRITE_TIMEOUT", meaning: "time allowed for an HTTP response", parse: duration, fallback: 30 * time.Second,
	}
	idleTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_IDLE_TIMEOUT", meaning: "idle HTTP keep-alive timeout", parse: duration, fallback: 60 * time.Second,
	}
	requestTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_REQUEST_TIMEOUT", meaning: "time allowed for cancellable work on an admitted document request", parse: duration, fallback: 20 * time.Second,
	}
	shutdownTimeout = variable[time.Duration]{
		name: "FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT", meaning: "grace period for admitted requests during drain", parse: duration, fallback: 10 * time.Second,
	}
	maxInFlight = variable[int]{
		name: "FLASHLIGHT_HTTP_MAX_IN_FLIGHT", meaning: "number of concurrently admitted document requests", parse: count(math.MaxInt), fallback: 32,
	}
	maxHeaderBytes = variable[int]{
		name: "FLASHLIGHT_HTTP_MAX_HEADER_BYTES", meaning: "HTTP request headers and request line limit in bytes", parse: count(math.MaxInt32), fallback: http.DefaultMaxHeaderBytes,
	}
	btreeMemoryBudget = variable[int64]{
		name: "FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES", meaning: "Tarp B+tree working memory budget in bytes", parse: decimal(mebibyte, math.MaxInt64), fallback: 128 * mebibyte,
	}
	valueCacheBudget = variable[int64]{
		name: "FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES", meaning: "Tarp value cache budget in bytes", parse: decimal(mebibyte, math.MaxInt64), fallback: 128 * mebibyte,
	}
	targetSegmentBytes = variable[int64]{
		name: "FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES", meaning: "Tarp DATA segment rotation target in bytes", parse: decimal(mebibyte, math.MaxInt64), fallback: 256 * mebibyte,
	}
	readFileHandles = variable[int]{
		name: "FLASHLIGHT_TARP_READ_FILE_HANDLES", meaning: "Tarp reusable DATA read handles", parse: count(math.MaxInt), fallback: 256,
	}
	indexCollection = variable[string]{
		name: "FLASHLIGHT_INDEX_COLLECTION", meaning: "secondary index collection", parse: nonempty, required: true,
	}
	indexName = variable[string]{
		name: "FLASHLIGHT_INDEX_NAME", meaning: "secondary index name", parse: nonempty, required: true,
	}
	indexFields = variable[[]document.IndexField]{
		name: "FLASHLIGHT_INDEX_FIELDS", meaning: "ordered secondary index field definitions", parse: jsonArray[document.IndexField], required: true,
	}
)

type Database struct {
	DataDir string
	Options tarpstore.Options
}

func (env *environment) database() Database {
	return Database{
		DataDir: read(env, dataDir),
		Options: tarpstore.Options{
			BTreeMemoryBudgetBytes: read(env, btreeMemoryBudget),
			ValueCacheBudgetBytes:  read(env, valueCacheBudget),
			TargetSegmentBytes:     read(env, targetSegmentBytes),
			ReadFileHandles:        read(env, readFileHandles),
		},
	}
}

type Server struct {
	Database Database
	HTTP     httpserver.Config
	AdminDir string
}

func LoadServer(lookup Lookup) (Server, error) {
	env := environment{lookup: lookup}
	settings := Server{
		Database: env.database(),
		HTTP: httpserver.Config{
			Address:                 read(&env, listenAddr),
			TLSCertFile:             read(&env, tlsCertFile),
			TLSKeyFile:              read(&env, tlsKeyFile),
			ClientCAFile:            read(&env, tlsClientCAFile),
			DocumentClientURIs:      read(&env, tlsDocumentURIs),
			MetricsClientURIs:       read(&env, tlsMetricsURIs),
			AdminReaderClientURIs:   read(&env, tlsAdminReaderURIs),
			AdminOperatorClientURIs: read(&env, tlsAdminOperatorURIs),
			ReadHeaderTimeout:       read(&env, readHeaderTimeout),
			ReadTimeout:             read(&env, readTimeout),
			WriteTimeout:            read(&env, writeTimeout),
			IdleTimeout:             read(&env, idleTimeout),
			RequestTimeout:          read(&env, requestTimeout),
			ShutdownTimeout:         read(&env, shutdownTimeout),
			MaxInFlight:             read(&env, maxInFlight),
			MaxHeaderBytes:          read(&env, maxHeaderBytes),
		},
		AdminDir: read(&env, adminDir),
	}
	if env.err != nil {
		return Server{}, env.err
	}
	hasAdminClients := len(settings.HTTP.AdminReaderClientURIs)+len(settings.HTTP.AdminOperatorClientURIs) != 0
	if (settings.AdminDir != "") != hasAdminClients {
		return Server{}, errors.New("configure FLASHLIGHT_ADMIN_DIR together with at least one Admin API client URI")
	}
	return settings, nil
}

// LoadDatabase reads only the settings needed to open or initialize a database.
func LoadDatabase(lookup Lookup) (Database, error) {
	env := environment{lookup: lookup}
	settings := env.database()
	return settings, env.err
}

func LoadBackupDir(lookup Lookup) (string, error) {
	env := environment{lookup: lookup}
	path := read(&env, backupDir)
	return path, env.err
}

func LoadIndex(lookup Lookup, create bool) (document.IndexDefinition, error) {
	env := environment{lookup: lookup}
	definition := document.IndexDefinition{
		Collection: read(&env, indexCollection),
		Name:       read(&env, indexName),
	}
	if create {
		definition.Fields = read(&env, indexFields)
	}
	return definition, env.err
}
