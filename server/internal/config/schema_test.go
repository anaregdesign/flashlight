package config

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/httpserver"
	"github.com/anaregdesign/flashlight/server/internal/tarpstore"
)

func lookup(values map[string]string) Lookup {
	return func(name string) (string, bool) {
		value, exists := values[name]
		return value, exists
	}
}

func TestLoadServerDefaults(t *testing.T) {
	got, err := LoadServer(lookup(map[string]string{"FLASHLIGHT_DATA_DIR": "/srv/db"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Server{
		Database: Database{
			DataDir: "/srv/db",
			Options: tarpstore.Options{
				BTreeMemoryBudgetBytes: 128 << 20,
				ValueCacheBudgetBytes:  128 << 20,
				TargetSegmentBytes:     256 << 20,
				ReadFileHandles:        256,
			},
		},
		HTTP: httpserver.Config{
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
	values := map[string]string{
		"FLASHLIGHT_DATA_DIR":                       "/srv/db with spaces",
		"FLASHLIGHT_LISTEN_ADDR":                    "[::1]:9876",
		"FLASHLIGHT_TLS_CERT_FILE":                  "/tls/cert.pem",
		"FLASHLIGHT_TLS_KEY_FILE":                   "/tls/key.pem",
		"FLASHLIGHT_TLS_CLIENT_CA_FILE":             "/tls/ca.pem",
		"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS":       `["spiffe://apps/api,primary","spiffe://apps/worker"]`,
		"FLASHLIGHT_TLS_METRICS_CLIENT_URIS":        `[]`,
		"FLASHLIGHT_TLS_PROBE_CLIENT_URIS":          `["spiffe://apps/probe"]`,
		"FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT":       "750ms",
		"FLASHLIGHT_HTTP_READ_TIMEOUT":              "2s",
		"FLASHLIGHT_HTTP_WRITE_TIMEOUT":             "3s",
		"FLASHLIGHT_HTTP_IDLE_TIMEOUT":              "4s",
		"FLASHLIGHT_HTTP_REQUEST_TIMEOUT":           "5s",
		"FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT":          "6s",
		"FLASHLIGHT_HTTP_MAX_IN_FLIGHT":             "08",
		"FLASHLIGHT_HTTP_MAX_HEADER_BYTES":          "8192",
		"FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES": "1048576",
		"FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES":  "2097152",
		"FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES":      "16777216",
		"FLASHLIGHT_TARP_READ_FILE_HANDLES":         "12",
	}
	got, err := LoadServer(lookup(values))
	if err != nil {
		t.Fatal(err)
	}
	want := Server{
		Database: Database{
			DataDir: "/srv/db with spaces",
			Options: tarpstore.Options{
				BTreeMemoryBudgetBytes: 1 << 20,
				ValueCacheBudgetBytes:  2 << 20,
				TargetSegmentBytes:     16 << 20,
				ReadFileHandles:        12,
			},
		},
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

func TestLoadServerRejectsTargetSegmentBelowMinimum(t *testing.T) {
	_, err := LoadServer(lookup(map[string]string{
		"FLASHLIGHT_DATA_DIR":                  "/srv/db",
		"FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES": "16777215",
	}))
	if err == nil || !strings.Contains(err.Error(), "FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES:") || !strings.Contains(err.Error(), "16777216") {
		t.Fatalf("target segment below minimum: %v", err)
	}
}

func TestLoadServerRejectsInvalidSettings(t *testing.T) {
	if _, err := LoadServer(lookup(nil)); err == nil || !strings.Contains(err.Error(), "FLASHLIGHT_DATA_DIR is required") {
		t.Fatalf("missing database directory = %v", err)
	}
	for _, tc := range []struct{ name, input string }{
		{"FLASHLIGHT_DATA_DIR", " "},
		{"FLASHLIGHT_TLS_CLIENT_CA_FILE", ""},
		{"FLASHLIGHT_TLS_DOCUMENT_CLIENT_URIS", "null"},
		{"FLASHLIGHT_TLS_METRICS_CLIENT_URIS", `["spiffe://apps/metric"] []`},
		{"FLASHLIGHT_HTTP_READ_HEADER_TIMEOUT", "-1s"},
		{"FLASHLIGHT_HTTP_SHUTDOWN_TIMEOUT", "123"},
		{"FLASHLIGHT_HTTP_WRITE_TIMEOUT", "999999999999999h"},
		{"FLASHLIGHT_HTTP_MAX_IN_FLIGHT", "+5"},
		{"FLASHLIGHT_HTTP_MAX_HEADER_BYTES", "2147483648"},
		{"FLASHLIGHT_TARP_TARGET_SEGMENT_BYTES", "1MiB"},
		{"FLASHLIGHT_TARP_VALUE_CACHE_BUDGET_BYTES", "1048575"},
		{"FLASHLIGHT_TARP_BTREE_MEMORY_BUDGET_BYTES", "9223372036854775808"},
		{"FLASHLIGHT_TARP_READ_FILE_HANDLES", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]string{"FLASHLIGHT_DATA_DIR": "/srv/db"}
			values[tc.name] = tc.input
			_, err := LoadServer(lookup(values))
			if err == nil || !strings.HasPrefix(err.Error(), tc.name+": ") {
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
