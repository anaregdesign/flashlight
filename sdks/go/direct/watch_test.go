package direct_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	pb "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	pbconnect "github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/sdks/go/direct"
)

type watchProbe struct {
	connect.UnaryInterceptorFunc
	run connect.StreamingHandlerFunc
}

func (p watchProbe) WrapStreamingHandler(connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return p.run
}

func TestWatchSaturationLeavesUnaryACKAvailableAndDrainCancels(t *testing.T) {
	rt := admittedRuntime(t, direct.Limits{MaxInFlight: 1, WriteTimeout: time.Second})
	stopped := make(chan struct{})
	_, handler := rt.Handler(app, watchProbe{
		UnaryInterceptorFunc: func(connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, r connect.AnyRequest) (connect.AnyResponse, error) {
				if _, bounded := ctx.Deadline(); !bounded || r.Spec().Procedure != pbconnect.DocumentServiceAckChangesProcedure {
					return nil, context.DeadlineExceeded
				}
				return connect.NewResponse(&pb.AckChangesResponse{NextOffset: 7}), nil
			}
		},
		run: func(ctx context.Context, stream connect.StreamingHandlerConn) error {
			defer close(stopped)
			if _, bounded := ctx.Deadline(); bounded {
				return context.DeadlineExceeded
			}
			if err := stream.Send(&pb.WatchChangesResponse{}); err != nil {
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		},
	})
	s := httptest.NewUnstartedServer(handler)
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	defer rt.Drain()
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
	rt.Drain()
	select {
	case <-stopped:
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
		cfg := direct.Limits{MaxInFlight: 1, RequestTimeout: time.Second, WriteTimeout: 3 * time.Second}
		rt := admittedRuntime(t, cfg)
		calls := 0
		_, handler := rt.Handler(app, watchProbe{
			UnaryInterceptorFunc: func(next connect.UnaryFunc) connect.UnaryFunc { return next },
			run: func(ctx context.Context, stream connect.StreamingHandlerConn) error {
				calls++
				time.Sleep(10 * time.Second)
				if ctx.Err() != nil {
					t.Fatal("idle timeout applied to watch")
				}
				start := time.Now()
				err := stream.Send(&pb.WatchChangesResponse{})
				if err == nil || time.Since(start) != cfg.WriteTimeout || ctx.Err() != context.Canceled {
					t.Fatalf("blocked write after %v, ctx=%v: %v", time.Since(start), ctx.Err(), err)
				}
				return err
			},
		})
		for range 2 {
			w := &blockedWatchWriter{ResponseRecorder: httptest.NewRecorder()}
			req := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceWatchChangesProcedure, strings.NewReader("\x00\x00\x00\x00\x00"))
			req.Header.Set("Content-Type", "application/connect+proto")
			handler.ServeHTTP(w, req)
		}
		if calls != 2 {
			t.Fatalf("expected both watches admitted, got %d", calls)
		}
	})
}

// A stream can write successfully and still stall on Flush. The next watch
// must acquire the same single slot after cancellation.
type blockedFlushWriter struct {
	blockedWatchWriter
	flushes int
}

func (w *blockedFlushWriter) Write(p []byte) (int, error) {
	return w.ResponseRecorder.Write(p)
}

func (w *blockedFlushWriter) FlushError() error {
	w.flushes++
	if w.deadline.IsZero() {
		return os.ErrInvalid
	}
	time.Sleep(time.Until(w.deadline))
	return os.ErrDeadlineExceeded
}

func TestWatchFlushDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rt := admittedRuntime(t, direct.Limits{MaxInFlight: 1})
		calls := 0
		_, h := rt.Handler(app, watchProbe{
			UnaryInterceptorFunc: func(next connect.UnaryFunc) connect.UnaryFunc { return next },
			run: func(ctx context.Context, c connect.StreamingHandlerConn) error {
				calls++
				start := time.Now()
				_ = c.Send(&pb.WatchChangesResponse{})
				if time.Since(start) != 30*time.Second || ctx.Err() != context.Canceled {
					t.Fatal("flush deadline", time.Since(start), ctx.Err())
				}
				return ctx.Err()
			},
		})
		for range 2 {
			w := &blockedFlushWriter{blockedWatchWriter: blockedWatchWriter{ResponseRecorder: httptest.NewRecorder()}}
			req := httptest.NewRequest(http.MethodPost, pbconnect.DocumentServiceWatchChangesProcedure, strings.NewReader("\x00\x00\x00\x00\x00"))
			req.Header.Set("Content-Type", "application/connect+proto")
			h.ServeHTTP(w, req)
			if w.flushes == 0 {
				t.Fatal("no flush")
			}
		}
		if calls != 2 {
			t.Fatal("watch slot leaked")
		}
	})
}
