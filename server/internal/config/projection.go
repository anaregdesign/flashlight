package config

import (
	"errors"

	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
)

// Projection is the immutable snapshot for a single worker identity.
type Projection struct {
	db       Database
	worker   Worker
	governor governor.Config
	metrics  *operations.Metrics
}

func LoadProjection(lookup Lookup) (Projection, error) {
	if lookup == nil {
		return Projection{}, errors.New("projection configuration lookup required")
	}
	db, worker, err := LoadWorker(lookup)
	if err != nil {
		return Projection{}, err
	}
	limits, err := LoadGovernor(lookup)
	if err != nil {
		return Projection{}, err
	}
	return Projection{db: db, worker: worker, governor: limits}, nil
}

// Keyspaces returns the worker's single database for the host's grant check.
func (p Projection) Keyspaces() []string {
	if p.db.Keyspace == "" {
		return nil
	}
	return []string{p.db.Keyspace}
}

// WithWorkerMetrics connects the standalone command's protected listener.
func WithWorkerMetrics(p Projection, m *operations.Metrics) Projection {
	p.metrics = m
	return p
}

func UnpackProjection(p Projection) (Database, Worker, governor.Config, *operations.Metrics) {
	return p.db, p.worker, p.governor, p.metrics
}
