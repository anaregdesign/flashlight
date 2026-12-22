package integration

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
	hitch "github.com/anaregdesign/hitch/sdk"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Two live Servers share a manifest. No test-side collector is running.
func TestLiveHitchTTL(t *testing.T) {
	ctx, client := liveClient(t)
	_, peer := liveClientAt(t, os.Getenv("FLASHLIGHT_TEST_PEER_URL"))
	past, future := order("expired", "done", ""), order("retained", "done", "")
	past.Key.Collection, future.Key.Collection = "temporary", "temporary"
	past.GetPut().ExpireTime = timestamppb.New(time.UnixMicro(1))
	future.GetPut().ExpireTime = timestamppb.New(time.Now().Add(time.Hour).Truncate(time.Microsecond))
	apply(t, ctx, client, past, future)
	end := time.Now().Add(25 * time.Second)
	for {
		_, err := peer.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: past.Key}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			break
		}
		if err != nil || time.Now().After(end) {
			t.Fatalf("expired document still present: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	got, err := peer.Get(ctx, connect.NewRequest(&pb.GetRequest{Namespace: "flashlight", Key: future.Key, Mask: &pb.DocumentMask{}}))
	if err != nil || !got.Msg.Document.GetExpireTime().AsTime().Equal(future.GetPut().ExpireTime.AsTime()) {
		t.Fatal("future deadline changed", err)
	}
}

// Inject a loss at the public SDK boundary, with or without a real commit.
type dropReply struct {
	hitchstore.Keyspace
	commit bool
	calls  int
}

func (s *dropReply) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	s.calls++
	if s.commit {
		resp, err := s.Keyspace.Apply(ctx, req)
		if err != nil || resp.GetApplied() == nil {
			return resp, err
		}
	}
	return nil, hitch.ErrUnknownCommit
}

// An isolated third Namespace in the scale fixture has no automatic
// collector. Reopen the manifest after uncertain outcomes and race two
// independent collectors on a real validation conflict.
func TestLiveTTLRecovery(t *testing.T) {
	if os.Getenv("FLASHLIGHT_SCALE_FIXTURE") != "disposable" {
		t.Skip("requires disposable Stores")
	}
	ctx, stop := context.WithTimeout(t.Context(), 90*time.Second)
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
	space, err := client.Keyspace("flashlight.secondary")
	check(err)
	for start := time.Now(); ; {
		_, err = hitchstore.Open(ctx, space, nil)
		if errors.Is(err, hitchstore.ErrUninitialized) {
			break
		}
		if err == nil || time.Since(start) > 45*time.Second {
			t.Fatal("expected empty fixture", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	check(hitchstore.Initialize(ctx, space, nil, nil, "sessions"))
	open := func(s hitchstore.Keyspace) *hitchstore.Store {
		t.Helper()
		store, err := hitchstore.Open(ctx, s, nil)
		check(err)
		return store
	}
	writer := open(space)
	deadline := document.UpdateTime(1)
	key := document.Key{Collection: "sessions", ID: "live"}
	put := func() {
		_, err := writer.Apply(ctx, []document.Operation{{Kind: document.Put, Key: key, Body: &pb.MapValue{}, ExpireTime: &deadline}})
		check(err)
	}
	for _, commit := range []bool{false, true} {
		put()
		drop := &dropReply{Keyspace: space, commit: commit}
		cursor := open(drop).TTLCollectors()[0]
		for n := 0; n < 12; n++ {
			err = cursor.Pass(ctx, 1)
			if err != nil {
				break
			}
		}
		if !errors.Is(err, document.ErrUnknownCommit) || drop.calls != 1 {
			t.Fatalf("commit %t, calls %d: %v", commit, drop.calls, err)
		}
		next := open(space)
		_, err = next.Get(ctx, key)
		if commit && !errors.Is(err, document.ErrNotFound) || !commit && err != nil {
			t.Fatalf("after reply loss, commit %t: %v", commit, err)
		}
		walk := next.TTLCollectors()[0]
		for range 4 {
			check(walk.Pass(ctx, 1))
		}
		if _, err = next.Get(ctx, key); !errors.Is(err, document.ErrNotFound) {
			t.Fatalf("reconciliation failed: %v", err)
		}
	}
	put()
	// Block both guarded transactions just before submitting to Hitch.
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	race := &raceTTL{Keyspace: space, ready: ready, release: release}
	done := make(chan error, 2)
	for range 2 {
		cursor := open(race).TTLCollectors()[0]
		go func() {
			for range 4 {
				if err := cursor.Pass(ctx, 1); err != nil {
					done <- err
					return
				}
			}
			done <- nil
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case err := <-done:
			t.Fatalf("did not reach concurrent commit: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(release)
	for range 2 {
		check(<-done)
	}
	if _, err = writer.Get(ctx, key); !errors.Is(err, document.ErrNotFound) {
		t.Fatal("concurrent cleanup", err)
	}
}

type raceTTL struct {
	hitchstore.Keyspace
	ready   chan struct{}
	release chan struct{}
}

func (s *raceTTL) Apply(ctx context.Context, req *hitch.ApplyRequest) (*hitch.ApplyResponse, error) {
	select {
	case s.ready <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-s.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.Keyspace.Apply(ctx, req)
}
