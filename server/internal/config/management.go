package config

import (
	"errors"

	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
)

var (
	operatorCert    = variable[string]{name: "FLASHLIGHT_HITCH_OPERATOR_CERT_FILE", meaning: "Hitch operator certificate chain PEM path", parse: nonempty, required: true}
	operatorKey     = variable[string]{name: "FLASHLIGHT_HITCH_OPERATOR_KEY_FILE", meaning: "Hitch operator private key PEM path", parse: nonempty, required: true}
	workerPrincipal = variable[string]{name: "FLASHLIGHT_PROJECTION_PRINCIPAL", meaning: "projection coordinator ID", parse: func(raw string) (string, error) {
		if !management.ValidPrincipal(raw) {
			return "", errors.New("invalid coordinator ID")
		}
		return raw, nil
	}}
	workerRoster   = variable[[]string]{name: "FLASHLIGHT_PROJECTION_WORKERS", meaning: "explicit worker roster", parse: jsonArray[string]}
	workerSelector = variable[string]{name: "FLASHLIGHT_PROJECTION_SELECTOR", meaning: "Kubernetes Pod label selector", parse: nonempty}
	externalGroups = variable[[]management.ExternalGroup]{name: "FLASHLIGHT_SUBSCRIPTIONS", meaning: "external subscription policies", parse: jsonArray[management.ExternalGroup]}
)

type Management struct {
	Database Database
	management.Config
}

func LoadManagement(lookup Lookup) (Management, error) {
	env := environment{lookup: lookup}
	m := Management{
		Database: env.connection(operatorCert, operatorKey),
		Config: management.Config{
			Keyspace: read(&env, hitchKeyspace),
			Feed:     read(&env, changes), Principal: read(&env, workerPrincipal),
			Workers: read(&env, workerRoster), Selector: read(&env, workerSelector), Groups: read(&env, externalGroups),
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
