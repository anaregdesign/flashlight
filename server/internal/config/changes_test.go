package config

import (
	"maps"
	"strings"
	"testing"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

func TestLoadInitializerChangeFeed(t *testing.T) {
	const name = "FLASHLIGHT_CHANGES"
	env := databaseEnv()
	const valid = `{"topic":"orders","partitions":256,"collections":["orders"]}`
	env[name] = valid
	_, _, feed, err := LoadInitializer(lookup(env))
	if err != nil || feed == nil || feed.Topic != "orders" || feed.Partitions != 256 || !feed.Includes("orders") {
		t.Fatalf("feed = %+v, %v", feed, err)
	}
	for reason, input := range map[string]string{
		"unknown field":        `{"topic":"orders","partitions":2,"collections":["orders"],"partitons":1}`,
		"trailing object":      valid + " {}",
		"null":                 "null",
		"bad topic":            `{"topic":"bad topic","partitions":1,"collections":["orders"]}`,
		"zero partitions":      `{"topic":"orders","partitions":0,"collections":["orders"]}`,
		"too many partitions":  `{"topic":"orders","partitions":257,"collections":["orders"]}`,
		"no collections":       `{"topic":"orders","partitions":1,"collections":[]}`,
		"duplicate collection": `{"topic":"orders","partitions":1,"collections":["orders","orders"]}`,
	} {
		t.Run(reason, func(t *testing.T) {
			env[name] = input
			if _, _, _, err := LoadInitializer(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("invalid feed %q: %v", input, err)
			}
		})
	}
}

func TestLoadServerRejectsMisspelledChangeBinding(t *testing.T) {
	env := databaseEnv()
	const name = "FLASHLIGHT_TLS_CHANGE_GROUPS"
	env[name] = `[{"uri":"spiffe://apps/consumer","group":"billing","grop":"audit"}]`
	if _, err := LoadServer(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
		t.Fatalf("misspelled group field: %v", err)
	}
}

func TestLoadWorkerIdentityAndPartition(t *testing.T) {
	const consumer = "FLASHLIGHT_PROJECTION_CONSUMER"
	const partition = "FLASHLIGHT_PROJECTION_PARTITION"
	env := databaseEnv()
	env[consumer] = "projector-1"
	env[partition] = "255"
	_, sub, err := LoadWorker(lookup(env))
	if err != nil || sub.Consumer != env[consumer] || sub.Partition != 255 || sub.Group != document.ProjectionGroup {
		t.Fatalf("worker subscription = %+v, %v", sub, err)
	}
	for _, name := range []string{consumer, partition} {
		missing := maps.Clone(env)
		delete(missing, name)
		if _, _, err := LoadWorker(lookup(missing)); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	for _, tc := range []struct{ name, value string }{
		{partition, ""}, {partition, "-1"}, {partition, "256"}, {partition, "0x1"},
		{consumer, ""}, {consumer, "bad id"}, {consumer, strings.Repeat("w", 65)},
	} {
		t.Run(tc.name+"/"+tc.value, func(t *testing.T) {
			bad := maps.Clone(env)
			bad[tc.name] = tc.value
			if _, _, err := LoadWorker(lookup(bad)); err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("bad worker setting %q: %v", tc.value, err)
			}
		})
	}
}
