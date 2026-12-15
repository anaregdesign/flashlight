package config

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/httpserver"
)

var changes = variable[*document.ChangeFeed]{
	name: "FLASHLIGHT_CHANGES", meaning: "immutable change feed for selected collections", parse: parseFeed,
}

func parseFeed(raw string) (*document.ChangeFeed, error) {
	var f document.ChangeFeed
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&f) != nil {
		return nil, errors.New("expected a change feed object")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing data")
	}
	return &f, f.Validate(nil)
}

var changeGroups = variable[[]httpserver.ChangeBinding]{
	name: "FLASHLIGHT_TLS_CHANGE_GROUPS", meaning: "change group assignments for verified document client URI SANs", parse: jsonArray[httpserver.ChangeBinding],
}

var workerPartition = variable[int]{name: "FLASHLIGHT_PROJECTION_PARTITION", meaning: "one zero-based projection partition", parse: func(raw string) (int, error) { n, err := decimal(0, 255)(raw); return int(n), err }, required: true}
var workerConsumer = variable[string]{name: "FLASHLIGHT_PROJECTION_CONSUMER", meaning: "unique worker identity", parse: func(raw string) (string, error) {
	if !document.ValidMessagingName(raw) {
		return "", errors.New("invalid worker name")
	}
	return raw, nil
}, required: true}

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
	} else if _, set := lookup(workerPartition.name); set {
		return db, sub, errors.New("FLASHLIGHT_PROJECTION_PARTITION conflicts with managed FLASHLIGHT_PROJECTION_PRINCIPAL")
	}
	return db, sub, env.err
}

func LoadRebuild(lookup Lookup) (Database, error) {
	env := environment{lookup: lookup}
	db := env.database()
	return db, env.err
}
