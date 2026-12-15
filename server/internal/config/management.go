package config

import (
	"errors"
	"regexp"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

var (
	operatorCert    = variable[string]{name: "FLASHLIGHT_HITCH_OPERATOR_CERT_FILE", meaning: "Hitch operator certificate chain PEM path", parse: nonempty, required: true}
	operatorKey     = variable[string]{name: "FLASHLIGHT_HITCH_OPERATOR_KEY_FILE", meaning: "Hitch operator private key PEM path", parse: nonempty, required: true}
	principalID     = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")
	workerPrincipal = variable[string]{name: "FLASHLIGHT_PROJECTION_PRINCIPAL", meaning: "projection coordinator ID", parse: func(raw string) (string, error) {
		if !principalID.MatchString(raw) {
			return "", errors.New("invalid coordinator ID")
		}
		return raw, nil
	}}
	workerRoster   = variable[[]string]{name: "FLASHLIGHT_PROJECTION_WORKERS", meaning: "explicit worker roster", parse: jsonArray[string]}
	workerSelector = variable[string]{name: "FLASHLIGHT_PROJECTION_SELECTOR", meaning: "Kubernetes Pod label selector", parse: nonempty}
	externalGroups = variable[[]ExternalGroup]{name: "FLASHLIGHT_SUBSCRIPTIONS", meaning: "external subscription policies", parse: jsonArray[ExternalGroup]}
)

type ExternalGroup struct {
	Group      string `json:"group"`
	Principal  string `json:"principal"`
	Collection string `json:"collection"`
	Retention  string `json:"retention"`
	Start      string `json:"start"`
}

type Management struct {
	Database  Database
	Feed      *document.ChangeFeed
	Principal string
	Workers   []string
	Selector  string
	Groups    []ExternalGroup
}

func LoadManagement(lookup Lookup) (Management, error) {
	env := environment{lookup: lookup}
	m := Management{
		Database: Database{
			Keyspace: read(&env, hitchKeyspace), Seeds: read(&env, hitchSeeds), CAFile: read(&env, hitchCA),
			CertificateFile: read(&env, operatorCert), KeyFile: read(&env, operatorKey), OperationTimeout: read(&env, hitchTimeout),
		},
		Feed: read(&env, changes), Principal: read(&env, workerPrincipal),
		Workers: read(&env, workerRoster), Selector: read(&env, workerSelector), Groups: read(&env, externalGroups),
	}
	if env.err != nil {
		return Management{}, env.err
	}
	if m.Feed == nil {
		return Management{}, errors.New("FLASHLIGHT_CHANGES is required for management")
	}
	if m.Selector != "" && m.Workers != nil || (m.Selector != "" || m.Workers != nil) != (m.Principal != "") {
		return Management{}, errors.New("supply FLASHLIGHT_PROJECTION_PRINCIPAL with exactly one of FLASHLIGHT_PROJECTION_SELECTOR or FLASHLIGHT_PROJECTION_WORKERS")
	}
	if m.Principal == "" && len(m.Groups) == 0 {
		return Management{}, errors.New("no subscription or assignment requested")
	}
	seen := map[string]bool{}
	for _, g := range m.Groups {
		if !document.ValidMessagingName(g.Group) || g.Group == document.ProjectionGroup || seen[g.Group] ||
			!principalID.MatchString(g.Principal) || g.Collection != "" && !m.Feed.Includes(g.Collection) ||
			g.Retention != "protected" && g.Retention != "replay" || g.Start != "origin" && g.Start != "earliest" && g.Start != "latest" {
			return Management{}, errors.New("invalid, duplicate or reserved group in FLASHLIGHT_SUBSCRIPTIONS")
		}
		seen[g.Group] = true
	}
	return m, nil
}
