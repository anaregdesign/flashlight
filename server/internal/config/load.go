package config

import (
	"time"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	hitch "github.com/anaregdesign/hitch/sdk"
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
	route := readRoute(env)
	settings := Database{Mode: route.Mode, Seeds: route.Seeds, Endpoint: route.Endpoint}
	settings.CAFile = read(env, hitchCA)
	settings.CertificateFile = read(env, cert)
	settings.KeyFile = read(env, key)
	env.checkCredentials(cert)
	settings.OperationTimeout = read(env, hitchTimeout)
	return settings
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
		Databases:          read(&env, databaseNames),
		Database:           env.connection(hitchCert, hitchKey),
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

type Worker struct {
	document.Subscription
	Principal string
}

func LoadWorker(lookup Lookup) (Database, Worker, error) {
	env := environment{lookup: lookup}
	db := env.database()
	sub := Worker{Principal: read(&env, workerPrincipal)}
	sub.Group, sub.Consumer = document.ProjectionGroup, read(&env, workerConsumer)
	if sub.Principal == "" {
		sub.Partition = uint32(read(&env, workerPartition))
	} else {
		env.reject(workerPartition.name, "managed projection")
	}
	return db, sub, env.err
}

func LoadRebuild(lookup Lookup) (Database, error) {
	env := environment{lookup: lookup}
	db := env.database()
	return db, env.err
}

type Management struct {
	Database Database
	management.Config
}

func LoadManagement(lookup Lookup) (Management, error) {
	env := environment{lookup: lookup}
	m := Management{
		Database: env.connection(operatorCert, operatorKey),
		Config: management.Config{
			Keyspace:  read(&env, hitchKeyspace),
			Feed:      read(&env, changes),
			Principal: read(&env, workerPrincipal),
			Workers:   read(&env, workerRoster),
			Selector:  read(&env, workerSelector),
			Groups:    read(&env, externalGroups),
		},
	}
	m.Database.Keyspace = m.Keyspace
	if env.err != nil {
		return Management{}, env.err
	}
	if err := m.Validate(); err != nil {
		return Management{}, err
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
	return c, c.Validate()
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
