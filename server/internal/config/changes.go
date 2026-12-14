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

func LoadWorker(lookup Lookup) (Database, document.Subscription, error) {
	env := environment{lookup: lookup}
	db := env.database()
	sub := document.Subscription{Group: document.ProjectionGroup, Partition: uint32(read(&env, workerPartition)), Consumer: read(&env, workerConsumer)}
	return db, sub, env.err
}

func LoadRebuild(lookup Lookup) (Database, error) {
	env := environment{lookup: lookup}
	db := env.database()
	return db, env.err
}
