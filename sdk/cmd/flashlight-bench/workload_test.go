package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdk"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestEnrichmentKeys(t *testing.T) {
	w := worker{options: options{documents: 32, batchSize: 32, batchMissing: 50}, random: rand.New(rand.NewPCG(1, 2))}
	unique := make(map[sdk.Key]bool)
	var misses int
	for _, key := range w.enrichmentKeys() {
		if unique[key] {
			t.Fatalf("unique control repeated %s", key.ID)
		}
		unique[key] = true
		if strings.HasPrefix(string(key.ID), missingReferencePrefix) {
			misses++
		}
	}
	if misses == 0 || misses == w.batchSize {
		t.Fatalf("want a mix of seeded and missing references, got %d misses", misses)
	}

	w.batchDuplicate = 100
	keys := w.enrichmentKeys()
	for _, key := range keys[1:] {
		if key != keys[0] {
			t.Fatalf("duplicate control returned %s after %s", key.ID, keys[0].ID)
		}
	}
}

func TestExportRangeMatchesFixture(t *testing.T) {
	w := worker{
		options: options{documents: 1195, pageSize: 25, exportRange: 80, exportProjected: true},
		random:  rand.New(rand.NewPCG(1, 2)),
	}
	for range 50 {
		query, want := w.exportQuery()
		lower := query.NextRange.GetLower().GetTimestampValue().GetSeconds()
		upper := query.NextRange.GetUpper().GetTimestampValue().GetSeconds()
		selectedTenant := query.EqualPrefix[0].GetStringValue()
		got := 0
		for i := range w.documents {
			seconds := fixtureEpoch + int64(i)
			if seconds >= lower && seconds < upper && selectedTenant == tenant(i%w.tenants()) {
				got++
			}
		}
		if got != want || len(query.Mask) == 0 {
			t.Fatalf("export range selects %d fixture documents, want %d with projection", got, want)
		}
	}
}

func TestRollingRetentionContinuesFromWarmup(t *testing.T) {
	c := options{scenario: "rolling-retention", documents: 5, workers: 2, requestTimeout: time.Second}
	service := &retentionTestService{live: make(map[string]bool)}
	for i := range c.documents {
		service.live[string(c.documentKey(i).ID)] = true
	}
	_, handler := flashlightv1connect.NewDocumentServiceHandler(service)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := sdk.NewClient(server.Client(), server.URL)
	positions := make([]uint64, c.workers)
	for _, phase := range []string{"warmup", "measurement"} {
		got := measure(t.Context(), c, client, client, positions, phase, 50*time.Millisecond)
		if got.Attempts == 0 || got.Successes != got.Attempts || got.Operations["apply_replace"].DocumentsWritten != got.Successes {
			t.Fatalf("%s did not complete replacements: %+v", phase, got.Operations)
		}
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if len(service.live) != c.documents {
		t.Fatalf("live documents = %d, want %d", len(service.live), c.documents)
	}
}

type retentionTestService struct {
	flashlightv1connect.UnimplementedDocumentServiceHandler
	mu   sync.Mutex
	live map[string]bool
}

func (s *retentionTestService) Apply(_ context.Context, request *connect.Request[flashlightv1.ApplyRequest]) (*connect.Response[flashlightv1.ApplyResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ops := request.Msg.GetBatch()
	if len(ops) != 2 || ops[0].GetPut() == nil || ops[1].GetDelete() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("expected one Put and one Delete"))
	}
	added, expired := ops[0].GetKey().GetId(), ops[1].GetKey().GetId()
	if s.live[added] || !s.live[expired] {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("invalid retention position"))
	}
	s.live[added] = true
	delete(s.live, expired)
	return connect.NewResponse(&flashlightv1.ApplyResponse{UpdateTime: &timestamppb.Timestamp{Seconds: fixtureEpoch}}), nil
}
