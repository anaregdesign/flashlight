package config

import (
	"maps"
	"strings"
	"testing"

	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
)

func TestLoadInitializerChangeFeed(t *testing.T) {
	const name = "FLASHLIGHT_CHANGES"
	env := namespaceEnv()
	const valid = `{"topic":"orders","partitions":256,"collections":["orders"]}`
	env[name] = valid
	_, _, feed, _, err := LoadInitializer(lookup(env))
	if err != nil || feed == nil || feed.Topic != "orders" || feed.Partitions != 256 || !feed.Includes("orders") {
		t.Fatalf("feed = %+v, %v", feed, err)
	}
	for reason, input := range map[string]string{
		"unknown field":        `{"topic":"orders","partitions":2,"collections":["orders"],"partitons":1}`,
		"trailing object":      valid + " {}",
		"null":                 "null",
		"bad topic":            `{"topic":"bad topic","partitions":1,"collections":["orders"]}`,
		"zero partitions":      `{"topic":"orders","partitions":0,"collections":["orders"]}`,
		"too many partitions":  `{"topic":"orders","partitions":131073,"collections":["orders"]}`,
		"no collections":       `{"topic":"orders","partitions":1,"collections":[]}`,
		"duplicate collection": `{"topic":"orders","partitions":1,"collections":["orders","orders"]}`,
	} {
		t.Run(reason, func(t *testing.T) {
			env[name] = input
			if _, _, _, _, err := LoadInitializer(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("invalid feed %q: %v", input, err)
			}
		})
	}
}

func TestLoadServerRejectsMisspelledChangeBinding(t *testing.T) {
	env := namespaceEnv()
	const name = "FLASHLIGHT_TLS_CHANGE_GROUPS"
	env[name] = `[{"uri":"spiffe://apps/consumer","group":"billing","grop":"audit"}]`
	if _, err := LoadServer(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
		t.Fatalf("misspelled group field: %v", err)
	}
}

func TestLoadWorkerIdentityAndPartition(t *testing.T) {
	const consumer = "FLASHLIGHT_PROJECTION_CONSUMER"
	const partition = "FLASHLIGHT_PROJECTION_PARTITION"
	env := namespaceEnv()
	env[consumer] = "projector-1"
	env[partition] = "256"
	_, sub, err := LoadWorker(lookup(env))
	if err != nil || sub.Consumer != env[consumer] || sub.Partition != 256 || sub.Group != document.ProjectionGroup {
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
		{partition, ""}, {partition, "-1"}, {partition, "131072"}, {partition, "0x1"},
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

func TestManagedWorkerRejectsMixedAssignmentModes(t *testing.T) {
	env := namespaceEnv()
	env[workerPrincipal.name] = "projector"
	env[workerConsumer.name] = "uid"
	if _, sub, err := LoadWorker(lookup(env)); err != nil || sub.Principal != "projector" {
		t.Fatalf("worker = %+v, %v", sub, err)
	}
	env[workerPartition.name] = "1"
	if _, _, err := LoadWorker(lookup(env)); err == nil {
		t.Fatal("worker accepted both managed and static partitions")
	}
}

func TestManagementConfiguration(t *testing.T) {
	env := namespaceEnv()
	env[changes.name] = `{"topic":"changes","partitions":1,"collections":["orders"]}`
	env[workerPrincipal.name] = "projector"
	env[workerSelector.name] = "app=projector"
	env[healthAddr.name] = ":8081"
	env[externalGroups.name] = `[{"group":"reader","principal":"server","collection":"orders","retention":"replay","start":"earliest"}]`
	if _, err := LoadManagement(lookup(env)); err == nil {
		t.Fatal("accepted coordinator credentials for operator")
	}
	delete(env, hitchCert.name)
	delete(env, hitchKey.name)
	env[operatorCert.name] = "op.pem"
	env[operatorKey.name] = "op.key"
	if m, err := LoadManagement(lookup(env)); err != nil || m.HealthAddress != ":8081" || m.Selector == "" || len(m.Groups) != 1 || m.Namespace.CertificateFile != "op.pem" {
		t.Fatalf("settings %+v, %v", m, err)
	}
	for _, bad := range []string{"flashlight-projections", "bad group"} {
		env[externalGroups.name] = strings.Replace(env[externalGroups.name], "reader", bad, 1)
		if _, err := LoadManagement(lookup(env)); err == nil {
			t.Fatal("accepted invalid group")
		}
		env[externalGroups.name] = strings.Replace(env[externalGroups.name], bad, "reader", 1)
	}
	env[workerRoster.name] = `[]`
	if _, err := LoadManagement(lookup(env)); err == nil {
		t.Fatal("mixed discovery accepted")
	}
	delete(env, workerSelector.name)
	if m, err := LoadManagement(lookup(env)); err != nil || m.HealthAddress != "" || m.Workers == nil {
		t.Fatalf("missing explicit empty roster: %v", err)
	}
}

func TestLoadInitializerTTL(t *testing.T) {
	env := namespaceEnv()
	const name = "FLASHLIGHT_TTL_COLLECTIONS"
	env[name] = `["orders","outcomes"]`
	_, _, _, ttl, err := LoadInitializer(lookup(env))
	if err != nil || len(ttl) != 2 || ttl[0] != "orders" || ttl[1] != "outcomes" {
		t.Fatal(ttl, err)
	}
	for _, raw := range []string{"", "null", `["orders","orders"]`, `["bad/key"]`, `[""]`, `[] []`} {
		env[name] = raw
		if _, _, _, _, err := LoadInitializer(lookup(env)); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatal(raw, err)
		}
	}
}
