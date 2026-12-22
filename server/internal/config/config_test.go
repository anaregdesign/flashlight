package config

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestListenAddress(t *testing.T) {
	values := namespaceEnv()
	for _, addr := range []string{"127.0.0.1:1", "[::1]:65535", ":8080"} {
		values[listenAddr.name] = addr
		if got, err := LoadServer(lookup(values)); err != nil || got.HTTP.Address != addr {
			t.Errorf("parse %q: address %q, error %v", addr, got.HTTP.Address, err)
		}
	}
	for _, addr := range []string{"127.0.0.1:0", "[::1]:65536", "localhost:http", "0.0.0.0", " host:8080", "host:8080\n"} {
		values[listenAddr.name] = addr
		if _, err := LoadServer(lookup(values)); err == nil || !strings.Contains(err.Error(), listenAddr.name) {
			t.Errorf("invalid listener %q: %v", addr, err)
		}
	}
}

func TestSingleKeyspaceAndServerRegistry(t *testing.T) {
	values := namespaceEnv()
	values["FLASHLIGHT_NAMESPACE"] = "blog"
	values["FLASHLIGHT_NAMESPACES"] = `["blog","sns"]`
	values["SEARCHLIGHT_HITCH_MODE"] = "gateway"
	values["WHISTLE_HITCH_KEYSPACE"] = "other"
	db, _, _, _, err := LoadInitializer(lookup(values))
	if err != nil || db.Keyspace != "flashlight.blog" || db.Mode != Direct {
		t.Fatalf("initializer: %v, %v", db, err)
	}
	delete(values, "FLASHLIGHT_NAMESPACE")
	if _, _, _, _, err := LoadInitializer(lookup(values)); err == nil || !strings.Contains(err.Error(), namespaceSetting.name) {
		t.Fatalf("missing Keyspace: %v", err)
	}
	values["FLASHLIGHT_NAMESPACE"] = ""
	values["FLASHLIGHT_METRICS_LISTEN_ADDR"] = "invalid"
	server, err := LoadServer(lookup(values))
	if err != nil || !slices.Equal(server.Namespaces, []string{"blog", "sns"}) || server.Namespace.Keyspace != "" {
		t.Fatalf("Server registry: %v, %v", server, err)
	}
}

func TestCommandExamples(t *testing.T) {
	// Reuse the examples in the reference. Run separate variants for mutually
	// exclusive routes, assignments and discovery strategies.
	used := make(map[string]bool)
	for _, tc := range []struct {
		command string
		omit    string
		load    func(Lookup) error
	}{
		{"Server", "", func(l Lookup) error { _, err := LoadServer(l); return err }},
		{"hosting", "", func(l Lookup) error { _, err := LoadHosted(l); return err }},
		{"init", "", func(l Lookup) error { _, _, _, _, err := LoadInitializer(l); return err }},
		{"probe", "", func(l Lookup) error { _, err := LoadProbe(l); return err }},
		{"project", workerPrincipal.name, loadProject},
		{"project", workerPartition.name, loadProject},
		{"manage", workerRoster.name, loadManager},
		{"manage", workerSelector.name, loadManager},
		{"rebuild", "", loadRebuilder},
	} {
		for _, mode := range []HitchMode{Direct, Gateway} {
			values := map[string]string{}
			for _, d := range catalog {
				if d.name == tc.omit || d.rule.forMode(mode) == forbidden ||
					!slices.Contains(strings.Split(strings.TrimSuffix(d.scope, " (static)"), ", "), tc.command) {
					continue
				}
				values[d.name] = d.example
			}
			if _, ok := values[hitchMode.name]; ok {
				values[hitchMode.name] = string(mode)
			}
			if err := tc.load(lookup(values)); err != nil {
				t.Fatalf("%s %s examples: %v", tc.command, mode, err)
			}
			for name := range values {
				bad := maps.Clone(values)
				bad[name] = ""
				if err := tc.load(lookup(bad)); err == nil || !strings.Contains(err.Error(), name) {
					t.Errorf("%s %s did not reject empty %s: %v", tc.command, mode, name, err)
				}
				used[name] = true
			}
		}
	}
	for _, d := range catalog {
		if !used[d.name] {
			t.Errorf("%s was never exercised", d.name)
		}
	}
}

func loadProject(l Lookup) error {
	if _, _, err := LoadWorker(l); err != nil {
		return err
	}
	return loadBackground(l)
}

func loadRebuilder(l Lookup) error {
	if _, err := LoadRebuild(l); err != nil {
		return err
	}
	if _, err := LoadRepair(l); err != nil {
		return err
	}
	return loadBackground(l)
}

func loadBackground(l Lookup) error {
	if _, err := LoadGovernor(l); err != nil {
		return err
	}
	_, err := LoadMetrics(l)
	return err
}

func loadManager(l Lookup) error {
	if _, err := LoadManagement(l); err != nil {
		return err
	}
	_, err := LoadMetrics(l)
	return err
}
