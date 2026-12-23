package config

import (
	"errors"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	hitch "github.com/anaregdesign/hitch/sdk"
)

type Namespace struct {
	Names            []string // logical registrations for a projection process
	Mode             HitchMode
	Endpoint         string
	Keyspace         string
	Seeds            []hitch.SeedStore
	CAFile           string
	CertificateFile  string
	KeyFile          string
	OperationTimeout time.Duration
}

func (env *environment) namespace() Namespace {
	settings := env.connection(hitchCert, hitchKey)
	name := read(env, namespaceSetting)
	settings.Keyspace, _ = keyspaceName(name)
	return settings
}

func (env *environment) connection(cert, key variable[string]) Namespace {
	route := readRoute(env)
	settings := Namespace{Mode: route.Mode, Seeds: route.Seeds, Endpoint: route.Endpoint}
	settings.CAFile = read(env, hitchCA)
	settings.CertificateFile = read(env, cert)
	settings.KeyFile = read(env, key)
	env.checkCredentials(cert)
	settings.OperationTimeout = read(env, hitchTimeout)
	return settings
}

type Server struct {
	ApplyLatencyOutput string
	Namespaces         []string
	Namespace          Namespace
	HTTP               httpserver.Config
	Workloads          Workloads
}

func LoadServer(lookup Lookup) (Server, error) { return loadServer(lookup, true) }

func loadServer(lookup Lookup, standalone bool) (Server, error) {
	env := environment{lookup: lookup}
	var listener httpserver.Config
	if standalone {
		listener.Address = read(&env, listenAddr)
		listener.HealthAddress = read(&env, healthAddr)
		listener.TLSCertFile = read(&env, tlsCertFile)
		listener.TLSKeyFile = read(&env, tlsKeyFile)
		listener.ReadHeaderTimeout = read(&env, readHeaderTimeout)
		listener.ReadTimeout = read(&env, readTimeout)
		listener.IdleTimeout = read(&env, idleTimeout)
		listener.ShutdownTimeout = read(&env, shutdownTimeout)
		listener.MaxHeaderBytes = read(&env, maxHeaderBytes)
	} else {
		for _, key := range []string{listenAddr.name, healthAddr.name, tlsCertFile.name, tlsKeyFile.name, readHeaderTimeout.name, readTimeout.name, idleTimeout.name, shutdownTimeout.name, maxHeaderBytes.name} {
			env.reject(key, "an external host")
		}
	}
	listener.ClientCAFile = read(&env, tlsClientCAFile)
	listener.DocumentClientURIs = read(&env, tlsDocumentURIs)
	listener.MetricsClientURIs = read(&env, tlsMetricsURIs)
	listener.ChangeGroups = read(&env, changeGroups)
	listener.WriteTimeout = read(&env, writeTimeout)
	listener.RequestTimeout = read(&env, requestTimeout)
	listener.MaxInFlight = read(&env, maxInFlight)
	settings := Server{
		ApplyLatencyOutput: read(&env, outputFile),
		Namespaces:         read(&env, namespaceNames),
		Namespace:          env.connection(hitchCert, hitchKey),
		HTTP:               listener,
		Workloads:          read(&env, workerWorkloads),
	}
	if env.err != nil {
		return Server{}, env.err
	}
	return settings, nil
}

// LoadWorkerProduct reads only the settings needed by Flashlight's own
// workers. Calling it is an explicit worker selection; omitted workloads
// default to projection, while callers that do not call it select none.
func LoadWorkerProduct(lookup Lookup) (Server, error) {
	if lookup == nil {
		return Server{}, errors.New("worker configuration lookup required")
	}
	env := environment{lookup: lookup}
	settings := Server{
		ApplyLatencyOutput: read(&env, outputFile),
		Namespaces:         read(&env, namespaceNames),
		Namespace:          env.connection(hitchCert, hitchKey),
		Workloads:          read(&env, workerWorkloads),
	}
	if env.err != nil {
		return Server{}, env.err
	}
	if !settings.Workloads.Selected() {
		settings.Workloads = Workloads{Projection: true}
	}
	return settings, nil
}

func LoadInitializer(lookup Lookup) (Namespace, []document.IndexDefinition, *document.ChangeFeed, []string, error) {
	env := environment{lookup: lookup}
	settings := env.namespace()
	definitions := read(&env, indexes)
	feed := read(&env, changes)
	ttl := read(&env, ttlCollections)
	return settings, definitions, feed, ttl, env.err
}

// LoadHealthAddress reads the optional listener for the standalone projector.
func LoadHealthAddress(lookup Lookup) (string, error) {
	env := environment{lookup: lookup}
	addr := read(&env, healthAddr)
	return addr, env.err
}

type Worker struct {
	document.Subscription
	Principal string
}

func LoadWorker(lookup Lookup) (Namespace, Worker, error) {
	env := environment{lookup: lookup}
	db := env.connection(hitchCert, hitchKey)
	db.Names = read(&env, namespaceNames)
	sub := Worker{Principal: read(&env, workerPrincipal)}
	sub.Group, sub.Consumer = document.ProjectionGroup, read(&env, workerConsumer)
	if sub.Principal == "" {
		sub.Partition = uint32(read(&env, workerPartition))
	} else {
		env.reject(workerPartition.name, "managed projection")
	}
	return db, sub, env.err
}

func LoadRebuild(lookup Lookup) (Namespace, error) {
	env := environment{lookup: lookup}
	db := env.namespace()
	return db, env.err
}

type Management struct {
	HealthAddress string
	Namespace     Namespace
	management.Config
}

func LoadManagement(lookup Lookup) (Management, error) {
	env := environment{lookup: lookup}
	m := Management{
		HealthAddress: read(&env, healthAddr),
		Namespace:     env.connection(operatorCert, operatorKey),
		Config: management.Config{
			Namespace: read(&env, namespaceSetting),
			Feed:      read(&env, changes),
			Principal: read(&env, workerPrincipal),
			Workers:   read(&env, workerRoster),
			Selector:  read(&env, workerSelector),
			Groups:    read(&env, externalGroups),
		},
	}
	m.Namespace.Keyspace, _ = keyspaceName(m.Config.Namespace)
	if env.err != nil {
		return Management{}, env.err
	}
	if err := m.Validate(); err != nil {
		return Management{}, err
	}
	if m.Selector == "" {
		// A fixed roster or subscription command executes once.
		m.HealthAddress = ""
	}
	return m, nil
}

// Background listeners share the Server's mTLS settings. Disabled listeners
// do not read server credentials or any inbound grants.
func LoadMetrics(lookup Lookup) (httpserver.Config, error) {
	env := environment{lookup: lookup}
	c := httpserver.Config{Address: read(&env, backgroundAddr)}
	if c.Address != "" {
		c.TLSCertFile = read(&env, tlsCertFile)
		c.TLSKeyFile = read(&env, tlsKeyFile)
		c.ClientCAFile = read(&env, tlsClientCAFile)
		c.MetricsClientURIs = read(&env, tlsMetricsURIs)
	}
	return c, env.err
}

func LoadGovernor(lookup Lookup) (governor.Config, error) {
	c, err := LoadGovernorSettings(lookup)
	if err != nil {
		return c, err
	}
	return c, c.Validate()
}

func LoadGovernorSettings(lookup Lookup) (governor.Config, error) {
	env := environment{lookup: lookup}
	c := governor.Config{
		Concurrency:      read(&env, parallel),
		BatchKeys:        read(&env, batchKeys),
		WorkMiB:          read(&env, workMiB),
		MinInterval:      read(&env, minInterval),
		ApplyLatencyFile: read(&env, sampleFile),
		ApplyBudget:      read(&env, applyBudget),
	}
	if env.err != nil {
		return c, env.err
	}
	return c, nil
}

type Repair struct {
	RunID, CheckpointFile string
	Resume                bool
}

func LoadRepair(lookup Lookup) (Repair, error) {
	env := environment{lookup: lookup}
	c := Repair{RunID: read(&env, runID), CheckpointFile: read(&env, checkpoint), Resume: read(&env, resume)}
	if env.err != nil {
		return c, env.err
	}
	return c, c.validate()
}
