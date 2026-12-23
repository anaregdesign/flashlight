package config

import (
	"errors"

	"github.com/anaregdesign/flashlight/sdks/go/direct/governor"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
)

// Projection is the immutable snapshot for a single worker identity.
type Projection struct {
	db       Namespace
	worker   Worker
	governor governor.Config
	metrics  *operations.Metrics
}

func LoadProjection(lookup Lookup) (Projection, error) {
	return loadProjection(lookup, true)
}

// LoadProjectionForHosting defers feedback-source validation until the host
// links an in-process serving sample or opens the split-deployment file source.
func LoadProjectionForHosting(lookup Lookup) (Projection, error) {
	return loadProjection(lookup, false)
}

func loadProjection(lookup Lookup, validate bool) (Projection, error) {
	if lookup == nil {
		return Projection{}, errors.New("projection configuration lookup required")
	}
	db, worker, err := LoadWorker(lookup)
	if err != nil {
		return Projection{}, err
	}
	var limits governor.Config
	if validate {
		limits, err = LoadGovernor(lookup)
	} else {
		limits, err = LoadGovernorSettings(lookup)
	}
	if err != nil {
		return Projection{}, err
	}
	return Projection{db: db, worker: worker, governor: limits}, nil
}

// Keyspaces lists all projection destinations for the host's grant check.
func (p Projection) Keyspaces() []string {
	return NamespaceKeyspaces(p.db.Names)
}

// WithWorkerMetrics connects the standalone command's protected listener.
func WithWorkerMetrics(p Projection, m *operations.Metrics) Projection {
	p.metrics = m
	return p
}

func WithServingSampleSource(p Projection, source func() governor.Sample) (Projection, error) {
	if source == nil || p.governor.ApplyBudget == 0 {
		return Projection{}, errors.New("serving sample linkage requires projection feedback")
	}
	p.governor.ApplyLatencyFile = ""
	p.governor.ApplyLatencySource = source
	if err := p.governor.Validate(); err != nil {
		return Projection{}, err
	}
	return p, nil
}

func UnpackProjection(p Projection) (Namespace, Worker, governor.Config, *operations.Metrics) {
	return p.db, p.worker, p.governor, p.metrics
}
