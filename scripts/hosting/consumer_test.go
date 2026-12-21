// Compiled outside the checkout against the public Go modules. This is run
// only inside the isolated, disposable three-Store Hitch fixture.
package consumer

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/camp/workerpool"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/server/hosting"
)

func TestExternalHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cfg, err := hosting.Load(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Keyspaces(), []string{"flashlight.flashlight", "flashlight.secondary"}) {
		t.Fatal(cfg.Keyspaces())
	}
	roots := x509.NewCertPool()
	ca, err := os.ReadFile(cfg.ClientCAFile())
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		t.Fatal("client CA", err)
	}
	cert := func(dir string) tls.Certificate {
		pair, err := tls.LoadX509KeyPair(dir+"/cert.pem", dir+"/key.pem")
		if err != nil {
			t.Fatal(err)
		}
		return pair
	}
	client := func(dir string) *http.Client {
		transport := &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{
			RootCAs: roots, ServerName: "flashlight", Certificates: []tls.Certificate{cert(dir)}, MinVersion: tls.VersionTLS13,
		}}
		t.Cleanup(transport.CloseIdleConnections)
		return &http.Client{Transport: transport, Timeout: 45 * time.Second}
	}
	app, monitor := client("/app"), client("/monitor")
	open := func() (*hosting.Runtime, string) {
		rt, err := hosting.Open(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { rt.Close() })
		if !rt.Ready(ctx) {
			t.Fatal("not ready")
		}
		mux := http.NewServeMux()
		path, handler := rt.Handler()
		if path != "/flashlight.v1.DocumentService/" {
			t.Fatal(path)
		}
		mux.Handle(path, handler)
		mux.Handle("GET /metrics", rt.Metrics())
		server := httptest.NewUnstartedServer(mux)
		server.EnableHTTP2 = true
		server.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots, MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert("/tls")}}
		server.StartTLS()
		t.Cleanup(func() { rt.Drain(); server.Close() })
		return rt, server.URL
	}
	scrape := func(url string) string {
		res, err := monitor.Get(url + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatal("scrape", res.Status, err)
		}
		return string(raw)
	}
	rt, url := open()
	const name = "flashlight"
	key := sdk.Key{Collection: "notes", ID: "hosted"}
	db := sdk.NewClient(app, url).Namespace(name)
	if _, err := db.Put(ctx, key, `{"status":"hosted"}`, sdk.Exists(false)); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{url, os.Getenv("FIXTURE_PEER")} {
		product := sdk.NewClient(app, endpoint).Namespace(name)
		if got, err := product.Get(ctx, key); err != nil || got.Fields["status"].GetStringValue() != "hosted" {
			t.Fatal("Get", got, err)
		}
		if got, err := product.BatchGet(ctx, []sdk.Key{key}); err != nil || len(got) != 1 || got[0].Document == nil {
			t.Fatal("BatchGet", got, err)
		}
		if page, err := product.List(ctx, "notes", 10, ""); err != nil || len(page.Documents) == 0 {
			t.Fatal("List", page, err)
		}
		tuple := []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: "resolved"}}}
		if got, err := product.Count(ctx, "tickets", "by_status", tuple); err != nil || got != 1 {
			t.Fatal("Count", got, err)
		}
		if page, err := product.Query(ctx, sdk.Query{Collection: "tickets", Index: "by_status", EqualPrefix: tuple, AllowEventual: true}); err != nil || len(page.Documents) != 1 {
			t.Fatal("Query", page, err)
		}
		if _, err := sdk.NewClient(monitor, endpoint).Namespace(name).Put(ctx, key, `{"status":"forbidden"}`, nil); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatal("metrics grant allowed Apply", err)
		}
		if _, err := product.Get(ctx, sdk.Key{Collection: "notes", ID: "absent"}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatal("missing document", err)
		}
		metrics := scrape(endpoint)
		for _, sample := range []string{`flashlight_rpc_requests_total{code="ok",method="Get"}`, `flashlight_rpc_requests_total{code="not_found",method="Get"}`, `flashlight_rpc_admission_capacity{pool="watch"}`} {
			if !strings.Contains(metrics, sample) {
				t.Fatal("missing sample", sample)
			}
		}
	}
	receive := func(url string) *pb.WatchChangesResponse {
		api := pbconnect.NewDocumentServiceClient(app, url)
		watch := func() (*connect.ServerStreamForClient[pb.WatchChangesResponse], error) {
			return api.WatchChanges(ctx, connect.NewRequest(&pb.WatchChangesRequest{Namespace: name, Consumer: "ticket-audit"}))
		}
		stream, err := watch()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stream.Close() })
		for stream.Receive() {
			m := stream.Msg()
			if len(m.Changes) == 0 {
				continue
			}
			if len(m.Changes) != 1 || m.Changes[0].Key.Id != "hosted" {
				t.Fatal(m)
			}
			extra, err := watch()
			if err == nil {
				defer extra.Close()
				if extra.Receive() {
					t.Fatal("second watch admitted")
				}
				err = extra.Err()
			}
			if connect.CodeOf(err) != connect.CodeResourceExhausted {
				t.Fatal(err)
			}
			if !strings.Contains(scrape(url), `flashlight_rpc_admission_rejections_total{pool="watch",reason="overloaded"} 1`) {
				t.Fatal("rejection count")
			}
			return m
		}
		t.Fatalf("watch: %v", stream.Err())
		return nil
	}
	other := sdk.NewClient(app, url).Namespace("secondary")
	if _, err := other.Put(ctx, key, `{"status":"other"}`, sdk.Exists(false)); err != nil {
		t.Fatal(err)
	}
	first := receive(url)
	// A real outstanding range at offset zero in the other Namespace must
	// survive an ACK carrying the primary Namespace's token.
	api := pbconnect.NewDocumentServiceClient(app, os.Getenv("FIXTURE_PEER"))
	otherPage := func() *pb.WatchChangesResponse {
		stream, err := api.WatchChanges(ctx, connect.NewRequest(&pb.WatchChangesRequest{Namespace: "secondary", Consumer: "ticket-audit"}))
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		for stream.Receive() {
			if len(stream.Msg().Changes) > 0 {
				return stream.Msg()
			}
		}
		t.Fatal("secondary stream", stream.Err())
		return nil
	}
	before := otherPage()
	if _, err := api.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "secondary", Consumer: "ticket-audit", AckToken: first.AckToken})); err == nil {
		t.Fatal("cross-Namespace ACK accepted")
	}
	after := otherPage()
	if before.NextOffset != after.NextOffset || !bytes.Equal(before.Changes[0].EventId, after.Changes[0].EventId) {
		t.Fatal("secondary progress moved")
	}
	if _, err := api.AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: "secondary", Consumer: "ticket-audit", AckToken: after.AckToken})); err != nil {
		t.Fatal("secondary ACK", err)
	}
	rt.Drain()
	if rt.Ready(ctx) {
		t.Fatal("ready during drain")
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	_, url = open()
	again := receive(url)
	if first.NextOffset != again.NextOffset || !bytes.Equal(first.Changes[0].EventId, again.Changes[0].EventId) {
		t.Fatal("lost unacknowledged change")
	}
	ack, err := pbconnect.NewDocumentServiceClient(app, url).AckChanges(ctx, connect.NewRequest(&pb.AckChangesRequest{Namespace: name, Consumer: "ticket-audit", AckToken: again.AckToken}))
	if err != nil || ack.Msg.NextOffset != again.NextOffset+1 {
		t.Fatal("ACK during watch saturation", ack, err)
	}
	t.Run("projection", func(t *testing.T) {
		testProjection(t, ctx, sdk.NewClient(app, url).Namespace(name))
	})
}

// The standalone worker has stopped. Only this independently opened projection
// can advance the async index. Write during both gaps and resume on the same
// assignment. The count must converge to one despite possible redelivery.
func testProjection(t *testing.T, ctx context.Context, db *sdk.Namespace) {
	cfg, err := hosting.LoadProjection(func(key string) (string, bool) {
		if key == "FLASHLIGHT_NAMESPACES" {
			return `["flashlight"]`, true
		}
		return os.LookupEnv(key)
	})
	if err != nil || !slices.Equal(cfg.Keyspaces(), []string{"flashlight.flashlight"}) {
		t.Fatal(cfg.Keyspaces(), err)
	}
	for i, status := range []string{"pending-first", "pending-next"} {
		key := sdk.Key{Collection: "tickets", ID: sdk.ID(status)}
		if _, err := db.Put(ctx, key, `{"status":"`+status+`"}`, sdk.Exists(false)); err != nil {
			t.Fatal(err)
		}
		tuple := []*sdk.Scalar{{Value: &sdk.Scalar_StringValue{StringValue: status}}}
		startup, ready := context.WithCancel(ctx)
		p, err := hosting.OpenProjection(startup, cfg)
		ready()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close() })
		if n, err := db.Count(ctx, "tickets", "by_status", tuple); err != nil || n != 0 {
			t.Fatal("open started projection", n, err)
		}
		run, stop := context.WithCancel(ctx)
		t.Cleanup(stop)
		finished := make(chan error, 1)
		if i == 0 {
			pool, err := workerpool.New(workerpool.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			if err := p.RegisterWorkers(pool); err != nil {
				t.Fatal(err)
			}
			go func() { finished <- pool.Run(run) }()
		} else {
			go func() { finished <- p.RunWorkers(run) }()
		}
		for {
			n, err := db.Count(ctx, "tickets", "by_status", tuple)
			if err != nil || n > 1 {
				t.Fatal("projection count", n, err)
			}
			if n == 1 {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case err := <-finished:
				t.Fatal("worker exited before convergence", err)
			case <-time.After(25 * time.Millisecond):
			}
		}
		if i == 0 {
			stop()
		} else if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		if err := p.RunWorkers(ctx); err == nil {
			t.Fatal("worker restarted after close")
		}
	}
}
