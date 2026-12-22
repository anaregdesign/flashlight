package config

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	hitch "github.com/anaregdesign/hitch/sdk"
)

func lookup(values map[string]string) Lookup {
	return func(name string) (string, bool) {
		value, exists := values[name]
		return value, exists
	}
}

func namespaceEnv() map[string]string {
	return map[string]string{
		"FLASHLIGHT_TLS_CERT_FILE":            "/tls/server.pem",
		"FLASHLIGHT_TLS_KEY_FILE":             "/tls/server.key",
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       "/tls/ca.pem",
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": `["spiffe://apps/app"]`,
		"FLASHLIGHT_NAMESPACE":                "flashlight", "FLASHLIGHT_NAMESPACES": `["flashlight"]`,
		"FLASHLIGHT_HITCH_MODE":      "direct",
		"FLASHLIGHT_HITCH_SEEDS":     "1=https://one:8443,2=https://two:8443,3=https://[::1]:8443",
		"FLASHLIGHT_HITCH_CA_FILE":   "/hitch/ca.pem",
		"FLASHLIGHT_HITCH_CERT_FILE": "/hitch/client.pem",
		"FLASHLIGHT_HITCH_KEY_FILE":  "/hitch/client.key",
	}
}

func testNamespace(timeout time.Duration) Namespace {
	return Namespace{
		Mode: Direct, OperationTimeout: timeout,
		CAFile: "/hitch/ca.pem", CertificateFile: "/hitch/client.pem", KeyFile: "/hitch/client.key",
		Seeds: []hitch.SeedStore{{StoreID: 1, Origin: "https://one:8443"}, {StoreID: 2, Origin: "https://two:8443"},
			{StoreID: 3, Origin: "https://[::1]:8443"}},
	}
}

func TestLoadServerDefaults(t *testing.T) {
	got, err := LoadServer(lookup(namespaceEnv()))
	if err != nil {
		t.Fatal(err)
	}
	want := Server{
		Namespaces: []string{"flashlight"}, Namespace: testNamespace(10 * time.Second),
		HTTP: httpserver.Config{
			TLSCertFile: "/tls/server.pem", TLSKeyFile: "/tls/server.key",
			ClientCAFile: "/tls/ca.pem", DocumentClientURIs: []string{"spiffe://apps/app"},
			Address: "127.0.0.1:8080", ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute,
			RequestTimeout: 20 * time.Second, ShutdownTimeout: 10 * time.Second,
			MaxInFlight: 32, MaxHeaderBytes: 1 << 20,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
}

func TestLoadServerOverrides(t *testing.T) {
	values := namespaceEnv()
	for name, value := range map[string]string{
		"FLASHLIGHT_LISTEN_ADDR":              "[::1]:9876",
		"FLASHLIGHT_TLS_CERT_FILE":            "/tls/cert.pem",
		"FLASHLIGHT_TLS_KEY_FILE":             "/tls/key.pem",
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":       "/tls/ca.pem",
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS": `["spiffe://apps/api,primary","spiffe://apps/worker"]`,
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":  `[]`,
		"FLASHLIGHT_TLS_PROBE_CLIENT_URIS":    `["spiffe://apps/probe"]`,
		"FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT": "750ms",
		"FLASHLIGHT_HTTP_READ_TIMEOUT":        "2s",
		"FLASHLIGHT_HTTP_WRITE_TIMEOUT":       "3s",
		"FLASHLIGHT_HTTP_IDLE_TIMEOUT":        "4s",
		"FLASHLIGHT_HTTP_REQUEST_TIMEOUT":     "5s",
		"FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT":    "6s",
		"FLASHLIGHT_HTTP_MAX_IN_FLIGHT":       "08",
		"FLASHLIGHT_HTTP_MAX_HEADER_BYTES":    "8192",
		"FLASHLIGHT_HITCH_OPERATION_TIMEOUT":  "8s",
	} {
		values[name] = value
	}
	got, err := LoadServer(lookup(values))
	if err != nil {
		t.Fatal(err)
	}
	want := Server{
		Namespaces: []string{"flashlight"}, Namespace: testNamespace(8 * time.Second),
		HTTP: httpserver.Config{
			Address: "[::1]:9876", TLSCertFile: "/tls/cert.pem", TLSKeyFile: "/tls/key.pem", ClientCAFile: "/tls/ca.pem",
			DocumentClientURIs: []string{"spiffe://apps/api,primary", "spiffe://apps/worker"}, MetricsClientURIs: []string{},
			ProbeClientURIs:   []string{"spiffe://apps/probe"},
			ReadHeaderTimeout: 750 * time.Millisecond, ReadTimeout: 2 * time.Second,
			WriteTimeout: 3 * time.Second, IdleTimeout: 4 * time.Second, RequestTimeout: 5 * time.Second,
			ShutdownTimeout: 6 * time.Second, MaxInFlight: 8, MaxHeaderBytes: 8192,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("overrides = %+v, want %+v", got, want)
	}
}

func TestLoadInitializer(t *testing.T) {
	values := namespaceEnv()
	values["FLASHLIGHT_INDEXES"] = `[{"collection":"orders","name":"by_status","fields":[{"path":["status"],"type":"string"}]}]`
	_, got, _, _, err := LoadInitializer(lookup(values))
	if err != nil || len(got) != 1 || got[0].Name != "by_status" {
		t.Fatalf("initializer catalog = %+v, %v", got, err)
	}
	values["FLASHLIGHT_INDEXES"] = `null`
	if _, _, _, _, err := LoadInitializer(lookup(values)); err == nil || !strings.Contains(err.Error(), "FLASHLIGHT_INDEXES") {
		t.Fatalf("initializer accepted a non-array catalog: %v", err)
	}
}

func TestLoadServerRejectsInvalidSettings(t *testing.T) {
	for name := range namespaceEnv() {
		if name == "FLASHLIGHT_NAMESPACE" {
			continue
		}
		values := namespaceEnv()
		delete(values, name)
		if _, err := LoadServer(lookup(values)); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	for _, tc := range []struct{ name, input string }{
		{"FLASHLIGHT_NAMESPACES", " "}, {"FLASHLIGHT_NAMESPACES", "[]"}, {"FLASHLIGHT_NAMESPACES", `["a","a"]`}, {"FLASHLIGHT_NAMESPACES", `["a"," "]`},
		{"FLASHLIGHT_HITCH_SEEDS", "1=https://one:8443,2=https://two:8443"},
		{"FLASHLIGHT_HITCH_SEEDS", "1=http://one:8443,2=https://two:8443,3=https://three:8443"},
		{"FLASHLIGHT_HITCH_SEEDS", "1=https://one:8443,1=https://two:8443,3=https://three:8443"},
		{"FLASHLIGHT_HITCH_SEEDS", "1=https://one:8443,2=https://one:8443,3=https://three:8443"},
		{"FLASHLIGHT_HITCH_SEEDS", "1=https://one:8443,2=https://ONE:8443,3=https://three:8443"},
		{"FLASHLIGHT_HITCH_SEEDS", "1=https://one,2=https://two:8443,3=https://three:8443"},
		{"FLASHLIGHT_HITCH_SEEDS", "1=https://name:secret@one:8443,2=https://two:8443,3=https://three:8443"},
		{"FLASHLIGHT_HITCH_OPERATION_TIMEOUT", "0s"},
		{"FLASHLIGHT_TLS_CLIENT_CA_FILE", ""},
		{"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS", "null"},
		{"FLASHLIGHT_TLS_METRICS_CLIENT_URIS", `["spiffe://apps/metric"] []`},
		{"FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT", "-1s"},
		{"FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT", "123"},
		{"FLASHLIGHT_HTTP_WRITE_TIMEOUT", "999999999999999h"},
		{"FLASHLIGHT_HTTP_MAX_IN_FLIGHT", "+5"},
		{"FLASHLIGHT_HTTP_MAX_HEADER_BYTES", "2147483648"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := namespaceEnv()
			values[tc.name] = tc.input
			_, err := LoadServer(lookup(values))
			if err == nil || !strings.HasPrefix(err.Error(), tc.name+": ") || strings.Contains(err.Error(), "secret") {
				t.Fatalf("invalid input error = %v", err)
			}
		})
	}
}

func TestLoadProbe(t *testing.T) {
	settings := map[string]string{
		"FLASHLIGHT_PROBE_URL":       "https://[::1]:8080/readyz",
		"FLASHLIGHT_PROBE_CA_FILE":   "/tls/server-ca.pem",
		"FLASHLIGHT_PROBE_CERT_FILE": "/tls/client.pem",
		"FLASHLIGHT_PROBE_KEY_FILE":  "/tls/client-key.pem",
	}
	got, err := LoadProbe(lookup(settings))
	if err != nil {
		t.Fatal(err)
	}
	if got.URL.String() != settings["FLASHLIGHT_PROBE_URL"] || got.CAFile != settings["FLASHLIGHT_PROBE_CA_FILE"] ||
		got.CertFile != settings["FLASHLIGHT_PROBE_CERT_FILE"] || got.KeyFile != settings["FLASHLIGHT_PROBE_KEY_FILE"] {
		t.Fatalf("probe settings = %+v", got)
	}
	if _, err := LoadProbe(lookup(nil)); err == nil || !strings.Contains(err.Error(), "FLASHLIGHT_PROBE_URL is required") {
		t.Fatalf("missing probe settings = %v", err)
	}
	for _, value := range []string{
		"http://localhost/readyz", "https:///readyz", "https://localhost/livez",
		"https://name:secret@localhost/readyz", "https://localhost/%72eadyz",
		"https://localhost/readyz?token=secret", "https://localhost/readyz?", "https://localhost/readyz#",
	} {
		settings["FLASHLIGHT_PROBE_URL"] = value
		if _, err := LoadProbe(lookup(settings)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid probe URL %q error = %v", value, err)
		}
	}
}

func TestGatewayCommandSettings(t *testing.T) {
	env := namespaceEnv()
	delete(env, hitchSeeds.name)
	env[hitchMode.name] = "gateway"
	env[hitchEndpoint.name] = "https://gateway:8443"
	env[workerConsumer.name] = "one"
	env[workerPartition.name] = "0"
	check := func(command string, db Namespace, err error) {
		t.Helper()
		if err != nil || db.Mode != Gateway || db.Endpoint != env[hitchEndpoint.name] || len(db.Seeds) != 0 {
			t.Fatalf("%s: %+v, %v", command, db, err)
		}
	}
	server, err := LoadServer(lookup(env))
	check("server", server.Namespace, err)
	init, _, _, _, err := LoadInitializer(lookup(env))
	check("init", init, err)
	worker, _, err := LoadWorker(lookup(env))
	check("project", worker, err)
	rebuild, err := LoadRebuild(lookup(env))
	check("rebuild", rebuild, err)
	env[changes.name] = `{"topic":"events","partitions":1,"collections":["books"]}`
	env[workerPrincipal.name] = "projector"
	env[workerRoster.name] = `["one"]`
	if _, err := LoadManagement(lookup(env)); err == nil {
		t.Fatal("accepted data credentials for Gateway administration")
	}
	delete(env, hitchCert.name)
	delete(env, hitchKey.name)
	env[operatorCert.name] = "ops.pem"
	env[operatorKey.name] = "ops.key"
	admin, err := LoadManagement(lookup(env))
	check("manage", admin.Namespace, err)
	env[hitchCert.name] = "client.pem"
	env[hitchKey.name] = "client.key"
	if _, err := LoadManagement(lookup(env)); err == nil {
		t.Fatal("accepted data and operator credentials together for management")
	}
	if _, err := LoadServer(lookup(env)); err == nil {
		t.Fatal("accepted operator credentials on the data server")
	}
	if admin.Namespace.CertificateFile != "ops.pem" || admin.Namespace.KeyFile != "ops.key" {
		t.Fatal("wrong admin credentials")
	}
}

func TestHitchConnectionRejectsAmbiguity(t *testing.T) {
	check := func(env map[string]string, setting string) {
		t.Helper()
		if _, err := LoadServer(lookup(env)); err == nil || !strings.Contains(err.Error(), setting) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("want rejection naming %s without secrets, got %v", setting, err)
		}
	}
	env := namespaceEnv()
	env[hitchMode.name] = "auto"
	check(env, hitchMode.name)
	env[hitchMode.name] = "direct"
	env[hitchEndpoint.name] = "https://gateway"
	check(env, hitchEndpoint.name)
	env[hitchMode.name] = "gateway"
	check(env, hitchSeeds.name)
	delete(env, hitchSeeds.name)
	delete(env, hitchEndpoint.name)
	check(env, hitchEndpoint.name)
	for _, invalid := range []string{"", "http://gateway", "https://user:secret@host", "https://:8443", "https://gateway:", "https://gateway:0", "https://gateway,other", "https://::1:443", "https://gateway:65536", "https://gateway/path", "https://gateway?key=secret", "https://gateway#secret"} {
		env[hitchEndpoint.name] = invalid
		check(env, hitchEndpoint.name)
	}
	for _, valid := range []string{"https://gateway", "https://[::1]:8443"} {
		env[hitchEndpoint.name] = valid
		if _, err := LoadServer(lookup(env)); err != nil {
			t.Fatal(err)
		}
	}
}
