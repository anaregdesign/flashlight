package integration

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
	"github.com/anaregdesign/flashlight/sdks/go/direct/hitchstore"
	"github.com/anaregdesign/flashlight/server/internal/command"
	"github.com/anaregdesign/flashlight/server/internal/config"
)

// This executable runs inside the isolated fixture network after the Remote
// clients have acknowledged their last outstanding range and disconnected.
func TestLiveDirect(t *testing.T) {
	if os.Getenv("FLASHLIGHT_DIRECT_FIXTURE") != "disposable" {
		t.Skip("requires scripts/check-hitch.sh")
	}
	settings, err := config.LoadRebuild(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	client, space, err := command.OpenHitch(settings)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	open := func() (*direct.Runtime, *sdk.Namespace) {
		t.Helper()
		r, err := direct.Open(ctx, direct.Config{Namespaces: []hitchstore.Keyspace{space}, Callers: map[string]string{"app": "external"}})
		if err != nil {
			t.Fatal(err)
		}
		local, err := r.NewClient("app")
		if err != nil {
			t.Fatal(err)
		}
		return r, local.Namespace("flashlight")
	}
	rt, db := open()
	defer rt.Close()
	tuple := []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: "resolved"}}}
	count, err := db.Count(ctx, "tickets", "by_status", tuple)
	if err != nil || count != 1 {
		t.Fatalf("projected count %d: %v", count, err)
	}
	page, err := db.Query(ctx, sdk.Query{Collection: "tickets", Index: "by_status", EqualPrefix: tuple, AllowEventual: true})
	if err != nil || len(page.Documents) != 1 || page.Documents[0].Key.ID != "a" {
		t.Fatal(page, err)
	}
	sub := sdk.Subscription{Consumer: ticketConsumer}
	key := sdk.Key{Collection: "notes", ID: "direct"}
	receive := func(db *sdk.Namespace) sdk.Delivery {
		t.Helper()
		stream, err := db.WatchChanges(ctx, sub)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		for {
			d, err := stream.Receive()
			if err != nil {
				t.Fatal(err)
			}
			if len(d.Changes) == 0 {
				continue
			}
			if len(d.Changes) != 1 || d.Changes[0].Key != key {
				t.Fatalf("unexpected Direct delivery %v", d)
			}
			return d
		}
	}
	if _, err := db.Put(ctx, key, `{"status":"ok"}`, sdk.Exists(false)); err != nil {
		t.Fatal(err)
	}
	first := receive(db)
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, db := open()
	defer reopened.Close()
	again := receive(db)
	if first.NextOffset != again.NextOffset || !bytes.Equal(first.Changes[0].EventID, again.Changes[0].EventID) {
		t.Fatal("reopened runtime missed pending delivery")
	}
	if next, err := db.AckChanges(ctx, sub, again.AckToken); err != nil || next != again.NextOffset+1 {
		t.Fatalf("Direct ACK %d: %v", next, err)
	}
}

func TestLiveReadDirectWrite(t *testing.T) {
	ctx, remote := liveClient(t)
	res, err := remote.Get(ctx, connect.NewRequest(&pb.GetRequest{
		Namespace: "flashlight", Key: &pb.DocumentKey{Collection: "notes", Id: "direct"},
	}))
	if err != nil || res.Msg.Document.Fields["status"].GetStringValue() != "ok" {
		t.Fatal("Remote did not observe Direct write", res, err)
	}
	watch := watchTickets(t, ctx, remote, false)
	defer watch.close()
	if d := watch.receive(t); d.NextOffset != d.EndOffset || len(d.Changes) > 0 {
		t.Fatal("Remote did not observe Direct ACK", d)
	}
}
