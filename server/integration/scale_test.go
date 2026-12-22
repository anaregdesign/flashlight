package integration

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/camp/workerpool"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
	"github.com/anaregdesign/flashlight/sdks/go/direct/operations"
	"github.com/anaregdesign/flashlight/server/hosting"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// TestScaleProjection exercises both hosts with real data and separate
// operator credentials. Only run against scripts/check-scale.sh.
func TestScaleProjection(t *testing.T) {
	if os.Getenv("FLASHLIGHT_SCALE_FIXTURE") != "disposable" {
		t.Skip("requires disposable Stores")
	}
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Minute)
	defer stop()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := config.LoadRebuild(os.LookupEnv)
	check(err)
	client, err := command.NewHitch(db)
	check(err)
	defer client.Close()
	db.CertificateFile, db.KeyFile = "/operator/cert.pem", "/operator/key.pem"
	admin, err := command.OpenAdmin(db)
	check(err)
	defer admin.Close()
	const principal = "flashlight-fixture"
	feed := &document.ChangeFeed{Topic: "changes", Partitions: 257, Collections: []string{"orders"}}
	index := document.IndexDefinition{Collection: "orders", Name: "by_status", Fields: []document.IndexField{{Path: []string{"status"}, Type: document.StringField}}, Async: true, Count: true}
	roster := make([]string, 257)
	for i := range roster {
		roster[i] = fmt.Sprintf("project-%03d", i)
	}
	var owner string
	var spaces []*hitch.Keyspace
	var services []*document.Service
	sub := hitch.Subscription{TopicID: "changes", Partition: 256, Group: document.ProjectionGroup, RoutingRevision: 1}
	for _, name := range []string{"flashlight", "replay"} {
		space, err := client.Keyspace("flashlight." + name)
		check(err)
		start := time.Now()
		for {
			_, err = hitchstore.Open(ctx, space, nil)
			if err == hitchstore.ErrUninitialized {
				break
			}
			if err == nil || time.Since(start) > 45*time.Second {
				t.Fatalf("empty fixture: %v", err)
			}
			time.Sleep(200 * time.Millisecond)
		}
		check(hitchstore.Initialize(ctx, space, []document.IndexDefinition{index}, feed))
		store, err := hitchstore.Open(ctx, space, nil)
		check(err)
		services = append(services, document.NewService(name, store))
		spaces = append(spaces, space)
		workers := roster
		if owner != "" {
			workers = []string{owner}
		}
		check(management.Manage(ctx, management.Config{Namespace: name, Feed: feed, Principal: principal, Workers: workers}, admin, nil))
		state, err := space.Inspect(ctx, sub)
		check(err)
		if len(state.Assignment.GetConsumer()) == 0 || owner != "" && owner != state.Assignment.Consumer {
			t.Fatal("missing assigned consumer")
		}
		owner = state.Assignment.Consumer
		t.Logf("namespace=%s 257 positions, %d workers, plan+init=%s", name, len(workers), time.Since(start))
	}
	lookup := func(key string) (string, bool) {
		switch key {
		case "FLASHLIGHT_PROJECTION_PRINCIPAL":
			return principal, true
		case "FLASHLIGHT_PROJECTION_CONSUMER":
			return owner, true
		case "FLASHLIGHT_NAMESPACES":
			return `["flashlight","replay"]`, true
		}
		return os.LookupEnv(key)
	}
	var id string
	for i := 0; ; i++ {
		id = fmt.Sprintf("order-%d", i)
		key := append(hitchstore.CollectionPrefix("orders"), id...)
		digest := sha256.Sum256(key)
		if binary.BigEndian.Uint32(digest[:4])%257 == 256 {
			break
		}
	}
	for run, mode := range []string{"standalone", "shared"} {
		if run > 0 {
			for _, space := range spaces {
				topic := &hitch.ClusterTopicPartition{Keyspace: space.Name(), TopicId: "changes", Partition: 256}
				before, err := space.Inspect(ctx, sub)
				check(err)
				for _, target := range []string{"replacement", owner} {
					state, err := space.Inspect(ctx, sub)
					check(err)
					_, err = admin.Control(ctx, &hitch.ClusterControlRequest{Topic: topic, Group: sub.Group, RoutingRevision: 1, Reason: "test reassignment", ExpectedIncarnation: state.Incarnation, ExpectedRevision: state.Revision, Action: hitch.ClusterControlAction_CONTROL_ACTION_ASSIGN, Assignment: &hitch.ClusterAssignment{Revision: state.Assignment.Revision + 1, Principal: principal, Consumer: target}})
					check(err)
				}
				after, err := space.Inspect(ctx, sub)
				check(err)
				if after.Generation <= before.Generation || after.NextOffset != 1 || after.Assignment.GetConsumer() != owner {
					t.Fatal("assignment ABA lost progress or fence")
				}
			}
		}
		cfg, err := hosting.LoadProjection(lookup)
		check(err)
		metrics := operations.New()
		p, err := hosting.OpenProjection(ctx, config.WithWorkerMetrics(cfg, metrics))
		check(err)
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan error, 1)
		if mode == "standalone" {
			go func() { done <- p.RunWorkers(work) }()
		} else {
			pool, err := workerpool.New(workerpool.DefaultLimits())
			check(err)
			check(p.RegisterWorkers(pool))
			if pool.Stats().Registered != 5 {
				t.Fatal("per-position registration", pool.Stats())
			}
			go func() { done <- pool.Run(work) }()
		}
		start := time.Now()
		for i, service := range services {
			status := fmt.Sprintf("open-%d-%d", run, i)
			_, err := service.Apply(ctx, []document.Operation{{Kind: document.Put, Key: document.Key{Collection: "orders", ID: id}, Body: &pb.MapValue{Fields: map[string]*pb.Value{"status": {Kind: &pb.Value_StringValue{StringValue: status}}}}}})
			check(err)
			for {
				state, err := spaces[i].Inspect(ctx, sub)
				check(err)
				if state.NextOffset == uint64(run+1) && state.EndOffset == state.NextOffset {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("worker stopped early: %v", err)
				case <-time.After(25 * time.Millisecond):
					if time.Since(start) > 30*time.Second {
						t.Fatalf("no durable progress in %s %s, next=%d end=%d", mode, spaces[i].Name(), state.NextOffset, state.EndOffset)
					}
				}
			}
			count, err := service.Count(ctx, document.Query{Collection: "orders", Index: "by_status", EqualPrefix: []document.Scalar{{Type: document.StringField, String: status}}})
			check(err)
			if count != 1 {
				t.Fatal("ACK without covering index", count)
			}
		}
		cancel()
		check(<-done)
		check(p.Close())
		sink := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(sink, httptest.NewRequest("GET", "/metrics", nil))
		if !strings.Contains(sink.Body.String(), `acked_events_total{partition="256"} 2`) {
			t.Fatal("missing ACK telemetry")
		}
		t.Logf("%s both namespaces partition=256 ACK=%d elapsed=%s", mode, run+1, time.Since(start))
	}
}
