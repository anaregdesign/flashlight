package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
)

type watchProbe struct {
	pbconnect.UnimplementedDocumentServiceHandler
	stopped chan struct{}
}

func (p *watchProbe) WatchChanges(ctx context.Context, _ *connect.Request[pb.WatchChangesRequest], stream *connect.ServerStream[pb.WatchChangesResponse]) error {
	defer close(p.stopped)
	if _, bounded := ctx.Deadline(); bounded {
		return connect.NewError(connect.CodeInternal, context.DeadlineExceeded)
	}
	if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func (p *watchProbe) AckChanges(ctx context.Context, _ *connect.Request[pb.AckChangesRequest]) (*connect.Response[pb.AckChangesResponse], error) {
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, connect.NewError(connect.CodeInternal, context.DeadlineExceeded)
	}
	return connect.NewResponse(&pb.AckChangesResponse{NextOffset: 7}), nil
}

func TestWatchSaturationLeavesUnaryACKAvailableAndDrainCancels(t *testing.T) {
	lifetime, drain := context.WithCancel(t.Context())
	probe := &watchProbe{stopped: make(chan struct{})}
	_, handler := pbconnect.NewDocumentServiceHandler(probe)
	cfg := testAdmissionConfig()
	cfg.MaxInFlight, cfg.WriteTimeout = 1, time.Second
	s := httptest.NewUnstartedServer(limitRPCRequests(lifetime, handler, nil, cfg, &atomic.Bool{}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	defer drain()
	// A Connect client deadline would also bound the watch. Use the transport
	// timeout here so the test can distinguish a server-imposed deadline.
	s.Client().Timeout = 5 * time.Second
	client := pbconnect.NewDocumentServiceClient(s.Client(), s.URL)
	watch, err := client.WatchChanges(t.Context(), connect.NewRequest(&pb.WatchChangesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	if !watch.Receive() {
		t.Fatalf("watch did not open: %v", watch.Err())
	}
	extra, err := client.WatchChanges(t.Context(), connect.NewRequest(&pb.WatchChangesRequest{}))
	if err == nil {
		defer extra.Close()
		if extra.Receive() {
			t.Fatal("second watch consumed a unary slot")
		}
		err = extra.Err()
	}
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("overload: %v", err)
	}
	ack, err := client.AckChanges(t.Context(), connect.NewRequest(&pb.AckChangesRequest{}))
	if err != nil || ack.Msg.NextOffset != 7 {
		t.Fatalf("ACK while saturated: %v, %v", ack, err)
	}
	drain()
	select {
	case <-probe.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("drain did not interrupt a waiting watch")
	}
}

type blockedWatchWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *blockedWatchWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func (w *blockedWatchWriter) Write([]byte) (int, error) {
	if w.deadline.IsZero() {
		return 0, os.ErrInvalid
	}
	time.Sleep(time.Until(w.deadline))
	return 0, os.ErrDeadlineExceeded
}

func TestSlowWatchWriterHasPerWriteDeadlineAndReleasesSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := testAdmissionConfig()
		cfg.MaxInFlight, cfg.WriteTimeout = 1, 3*time.Second
		calls := 0
		handler := limitRPCRequests(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			// A quiet stream may outlive both unary and HTTP write deadlines.
			time.Sleep(10 * time.Second)
			start := time.Now()
			if _, err := w.Write([]byte("frame")); err != os.ErrDeadlineExceeded || time.Since(start) != cfg.WriteTimeout {
				t.Fatalf("blocked write after %v: %v", time.Since(start), err)
			}
			if r.Context().Err() != context.Canceled {
				t.Fatal("failed write did not cancel upstream")
			}
		}), nil, cfg, &atomic.Bool{})
		for range 2 {
			writer := &blockedWatchWriter{ResponseRecorder: httptest.NewRecorder()}
			handler.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceWatchChangesProcedure, nil))
		}
		if calls != 2 {
			t.Fatal("watch slot was not released")
		}
	})
}
