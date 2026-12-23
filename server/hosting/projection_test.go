package hosting

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/anaregdesign/camp/workerpool"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore/hitchtest"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

func workerSettings() map[string]string {
	return map[string]string{
		"FLASHLIGHT_NAMESPACES":          `["alpha"]`,
		"FLASHLIGHT_HITCH_MODE":          "gateway",
		"FLASHLIGHT_HITCH_ENDPOINT":      "https://gateway:8443",
		"FLASHLIGHT_HITCH_CERT_FILE":     "/client.pem",
		"FLASHLIGHT_HITCH_KEY_FILE":      "/key.pem",
		"FLASHLIGHT_HITCH_CA_FILE":       "/roots.pem",
		"FLASHLIGHT_PROJECTION_CONSUMER": "one",
	}
}

func loadWorker(values map[string]string) (ProjectionConfig, error) {
	return LoadProjection(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
}

func TestProjectionValidation(t *testing.T) {
	if _, err := LoadProjection(nil); err == nil {
		t.Fatal("missing lookup")
	}
	if _, err := OpenProjection(t.Context(), ProjectionConfig{}); err == nil {
		t.Fatal("empty configuration")
	}
	values := workerSettings()
	values["FLASHLIGHT_PROJECTION_PARTITION"] = "0"
	cfg, err := loadWorker(values)
	if err != nil {
		t.Fatal(err)
	}
	keys := cfg.Keyspaces()
	keys[0] = "changed"
	values["FLASHLIGHT_NAMESPACES"] = `["beta"]`
	if !slices.Equal(cfg.Keyspaces(), []string{"flashlight.alpha"}) {
		t.Fatal(cfg.Keyspaces())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := OpenProjection(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := OpenProjection(t.Context(), cfg); err == nil {
		t.Fatal("missing credentials")
	}
	for k, v := range map[string]string{"FLASHLIGHT_PROJECTION_CONCURRENCY": "0", "FLASHLIGHT_NAMESPACES": "", "FLASHLIGHT_PROJECTION_CONSUMER": ""} {
		bad := workerSettings()
		bad["FLASHLIGHT_PROJECTION_PARTITION"] = "0"
		bad[k] = v
		if _, err := loadWorker(bad); err == nil {
			t.Fatal(k)
		}
	}
}

func TestLoadWorkersSelectionAndWorkerOnlyPublisherGuard(t *testing.T) {
	values := workerSettings()
	values["FLASHLIGHT_PROJECTION_PARTITION"] = "0"
	lookup := func(k string) (string, bool) { v, ok := values[k]; return v, ok }
	workers, err := LoadWorkers(lookup)
	if err != nil || workers.workloads != (config.Workloads{Projection: true}) {
		t.Fatalf("omitted workloads = %+v, %v", workers.workloads, err)
	}

	values["FLASHLIGHT_WORKLOADS"] = "ttl"
	workers, err = LoadWorkers(lookup)
	if err != nil || workers.workloads != (config.Workloads{TTL: true}) {
		t.Fatalf("TTL-only workloads = %+v, %v", workers.workloads, err)
	}
	values["FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE"] = "/run/flashlight/apply.json"
	workers, err = LoadWorkers(lookup)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWorkers(t.Context(), nil, workers); err == nil {
		t.Fatal("worker-only mode accepted serving Apply latency output")
	}
}

func TestWorkersConfigKeyspaces(t *testing.T) {
	for _, workload := range []string{"ttl", "projection", "ttl,projection"} {
		t.Run(workload, func(t *testing.T) {
			values := workerSettings()
			values["FLASHLIGHT_NAMESPACES"] = `["alpha","beta"]`
			values["FLASHLIGHT_WORKLOADS"] = workload
			values["FLASHLIGHT_PROJECTION_PARTITION"] = "0"
			cfg, err := LoadWorkers(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"flashlight.alpha", "flashlight.beta"}
			keys := cfg.Keyspaces()
			if !slices.Equal(keys, want) {
				t.Fatalf("keyspaces = %v, want %v", keys, want)
			}
			keys[0] = "changed"
			values["FLASHLIGHT_NAMESPACES"] = `["other"]`
			if got := cfg.Keyspaces(); !slices.Equal(got, want) {
				t.Fatalf("keyspaces changed after mutation: %v", got)
			}
		})
	}
}

func TestOpenWorkersUsesServingPublisherWithoutWorkerOutput(t *testing.T) {
	space := namedSpace{hitchtest.New(), "flashlight.alpha"}
	if err := hitchstore.Initialize(t.Context(), space.Space, nil, nil); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "serving-sample")
	sdkRuntime, err := direct.Open(t.Context(), direct.Config{
		Namespaces: []hitchstore.Keyspace{space}, ApplyLatencyOutput: output, CollectTTL: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sdkRuntime.Close()
	serving := &Runtime{
		sdk: sdkRuntime, workloads: config.Workloads{TTL: true}, namespaces: []string{"alpha"},
		publisherPath: output, publisherConfigured: true,
	}
	values := workerSettings()
	values["FLASHLIGHT_WORKLOADS"] = "ttl"
	workers, err := LoadWorkers(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenWorkers(t.Context(), serving, workers)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	pool, err := workerpool.New(workerpool.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err := opened.RegisterWorkers(pool); err != nil {
		t.Fatal(err)
	}
	if got := pool.Stats().Registered; got != 1 {
		t.Fatalf("registered tasks = %d, want the serving publisher only", got)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("idle publisher created output: %v", err)
	}
}

func TestOpenWorkersRejectsServingSelectionMismatch(t *testing.T) {
	values := workerSettings()
	values["FLASHLIGHT_WORKLOADS"] = "ttl"
	workers, err := LoadWorkers(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	for _, serving := range []*Runtime{
		{workloads: config.Workloads{Projection: true}, namespaces: []string{"alpha"}},
		{workloads: config.Workloads{TTL: true}, namespaces: []string{"beta"}},
	} {
		if _, err := OpenWorkers(t.Context(), serving, workers); err == nil {
			t.Fatal("accepted mismatched serving selection")
		}
		serving.active.Wait()
	}
	values["FLASHLIGHT_APPLY_LATENCY_OUTPUT_FILE"] = "/worker-output"
	workers, err = LoadWorkers(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "/other"} {
		serving := &Runtime{workloads: config.Workloads{TTL: true}, namespaces: []string{"alpha"}, publisherPath: path}
		if _, err := OpenWorkers(t.Context(), serving, workers); err == nil {
			t.Fatal("accepted conflicting worker publisher output")
		}
		serving.active.Wait()
	}
	serving := &Runtime{workloads: config.Workloads{TTL: true}, namespaces: []string{"alpha"}, publisherPath: "/worker-output"}
	opened, err := OpenWorkers(t.Context(), serving, workers)
	if err != nil {
		t.Fatal(err)
	}
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	serving.active.Wait()
}

func TestServingSampleLinkUsesPublishedBuffer(t *testing.T) {
	space := hitchtest.New()
	if err := hitchstore.Initialize(t.Context(), space, nil, nil); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "serving-sample")
	sdkRuntime, err := direct.Open(t.Context(), direct.Config{
		Namespaces: []hitchstore.Keyspace{space}, Callers: map[string]string{"app": ""},
		ApplyLatencyOutput: output,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sdkRuntime.Close()
	serving := &Runtime{sdk: sdkRuntime, publisherConfigured: true}

	values := workerSettings()
	values["FLASHLIGHT_PROJECTION_PARTITION"] = "0"
	values["FLASHLIGHT_PROJECTION_APPLY_LATENCY_FILE"] = filepath.Join(t.TempDir(), "external-sample")
	values["FLASHLIGHT_PROJECTION_APPLY_BUDGET"] = "1ms"
	cfg, err := loadWorker(values)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := LinkServingSamples(serving, cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, _, limits, _ := config.UnpackProjection(linked)
	if limits.ApplyLatencySource == nil || limits.ApplyLatencyFile != "" {
		t.Fatalf("serving linkage did not replace external reads: %+v", limits)
	}
}

type namedSpace struct {
	*hitchtest.Space
	name string
}

func (s namedSpace) Name() string { return s.name }

// Use real Direct dispatch on separate stores. Keep the endpoint's identity
// and registry fixed while independently changing the requested caller and DB.
func compareAccess(t *testing.T, row []string) {
	t.Helper()
	owner, caller, db, group := row[1], row[2], row[3], row[4]
	space := namedSpace{hitchtest.New(), "flashlight." + owner}
	if err := hitchstore.Initialize(t.Context(), space.Space, nil, nil); err != nil {
		t.Fatal(err)
	}
	r, err := direct.Open(t.Context(), direct.Config{Namespaces: []hitchstore.Keyspace{space}, Callers: map[string]string{owner: group}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c, err := r.NewClient(caller)
	if err == nil {
		_, err = c.Namespace(db).List(t.Context(), "notes", 1, "")
		if err != nil && connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatal(row, err)
		}
	} else if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatal(row, err)
	}
	if strconv.FormatBool(err == nil) != row[5] {
		t.Fatal(row, err)
	}
}

func compareWorker(t *testing.T, rows [][]string) {
	t.Helper()
	started := make(chan struct{})
	finished := make(chan error, 1)
	var active atomic.Bool
	var releases atomic.Int32
	p := Projection{
		run: func(ctx context.Context) error {
			active.Store(true)
			defer active.Store(false)
			close(started)
			<-ctx.Done()
			return nil
		},
		release: func() {
			if active.Load() {
				t.Error("release before join")
			}
			releases.Add(1)
		},
	}
	defer p.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, row := range rows {
		var err error
		switch row[2] {
		case "start":
			go func() { finished <- p.RunWorkers(ctx) }()
			if row[3] == "true" {
				select {
				case <-started:
				case err = <-finished:
					t.Fatal("early return", err)
				}
			} else {
				err = <-finished
			}
		case "finish":
			cancel()
			err = <-finished
		case "close":
			wasRunning := active.Load()
			err = p.Close()
			if wasRunning {
				if runErr := <-finished; runErr != nil {
					t.Fatal(runErr)
				}
			}
		default:
			t.Fatal(row)
		}
		if strconv.FormatBool(err == nil) != row[3] || strconv.FormatBool(active.Load()) != row[4] || strconv.FormatBool(releases.Load() == 1) != row[5] || releases.Load() > 1 {
			t.Fatalf("step %v, active=%v releases=%v err=%v", row, active.Load(), releases.Load(), err)
		}
	}
}

func TestProjectionContract(t *testing.T) {
	data, err := os.ReadFile("testdata/projection.tsv")
	if err != nil {
		t.Fatal(err)
	}
	var configs, access, steps int
	var trace [][]string
	for line := range strings.Lines(string(data)) {
		row := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		switch row[0] {
		case "config":
			values := workerSettings()
			if row[1] != "missing" {
				values["FLASHLIGHT_PROJECTION_PRINCIPAL"] = map[string]string{"valid": "projector", "empty": "", "invalid": "?"}[row[1]]
			}
			if row[2] != "missing" {
				values["FLASHLIGHT_PROJECTION_PARTITION"] = map[string]string{"valid": "256", "empty": "", "invalid": "131072"}[row[2]]
			}
			_, err := loadWorker(values)
			if strconv.FormatBool(err == nil) != row[3] {
				t.Fatal(row, err)
			}
			configs++
		case "access":
			compareAccess(t, row)
			access++
		case "step":
			if len(trace) > 0 && row[1] != trace[0][1] {
				compareWorker(t, trace)
				trace = nil
			}
			trace = append(trace, row)
			steps++
		default:
			t.Fatal(row)
		}
	}
	compareWorker(t, trace)
	if configs != 16 || access != 16 || steps != 13 {
		t.Fatal(configs, access, steps)
	}
}

func TestProjectionCloseWaitsForFailure(t *testing.T) {
	started, canceled, allow := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releases atomic.Int32
	p := Projection{
		run: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			close(canceled)
			<-allow
			return document.ErrUnknownCommit
		},
		release: func() { releases.Add(1) },
	}
	result := make(chan error, 1)
	go func() { result <- p.RunWorkers(t.Context()) }()
	<-started
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	<-canceled
	if releases.Load() != 0 {
		t.Error("released before return")
	}
	close(allow)
	wg.Wait()
	if err := <-result; !errors.Is(err, document.ErrUnknownCommit) || releases.Load() != 1 {
		t.Fatal(err, releases.Load())
	}
}

func TestProjectionStartCloseRace(t *testing.T) {
	for range 64 {
		var runs, releases atomic.Int32
		p := Projection{
			run: func(ctx context.Context) error {
				if releases.Load() != 0 {
					t.Error("started after release")
				}
				runs.Add(1)
				<-ctx.Done()
				return nil
			},
			release: func() { releases.Add(1) },
		}
		var wg sync.WaitGroup
		var accepted atomic.Int32
		for range 3 {
			wg.Go(func() {
				if p.RunWorkers(t.Context()) == nil {
					accepted.Add(1)
				}
			})
		}
		wg.Go(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		if runs.Load() != accepted.Load() || accepted.Load() > 1 || releases.Load() != 1 {
			t.Fatal(runs.Load(), accepted.Load(), releases.Load())
		}
	}
}

func TestBorrowedPoolDrainPreservesUnknown(t *testing.T) {
	lifetime, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered := make(chan struct{})
	var released atomic.Bool
	p := &Projection{lifetime: lifetime, cancel: cancel, release: func() { released.Store(true) }}
	p.tasks = []workerpool.Task{p.track(workerpool.Task{ID: "flashlight.alpha/0", Path: []string{"alpha", "flashlight", "0"}, Step: func(ctx context.Context) workerpool.Result {
		close(entered)
		<-ctx.Done()
		if released.Load() {
			t.Error("client released before completion")
		}
		return workerpool.Result{Err: document.ErrUnknownCommit}
	}})}
	pool, err := workerpool.New(workerpool.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.RegisterWorkers(pool); err != nil {
		t.Fatal(err)
	}
	if p.RegisterWorkers(pool) == nil || p.RunWorkers(t.Context()) == nil {
		t.Fatal("reused worker registration")
	}
	result := make(chan error, 1)
	go func() { result <- pool.Run(t.Context()) }()
	<-entered
	pool.Drain()
	<-result
	if err := p.Close(); !errors.Is(err, document.ErrUnknownCommit) || !released.Load() {
		t.Fatal(err, released.Load())
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}
