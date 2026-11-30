package tarpstore

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

func TestApplyCancellationAtCommitBoundary(t *testing.T) {
	const body = `{"state":"active"}`
	for _, tc := range []struct {
		name        string
		wantCommits int32
	}{
		{name: "before storage commit"},
		{name: "after storage commit starts", wantCommits: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			store, err := openTestStore(ctx, t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})

			var commits atomic.Int32
			commitStarted := make(chan struct{})
			allowCommit := make(chan struct{})
			store.apply = func(batch *tarp.WriteBatch) error {
				if commits.Add(1) == 1 {
					close(commitStarted)
				}
				<-allowCommit
				return store.db.Apply(batch)
			}
			if tc.wantCommits == 0 {
				store.mutation <- struct{}{}
			}
			release := sync.OnceFunc(func() {
				close(allowCommit)
				if tc.wantCommits == 0 {
					<-store.mutation
				}
			})
			defer release()

			observed := &observedApplyStore{
				Store:    store,
				started:  make(chan context.Context, 1),
				finished: make(chan error, 1),
			}
			_, handler := connectapi.NewHandler(document.NewService(observed))
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			client := flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL)
			keys := []*flashlightv1.DocumentKey{{Collection: "accounts", Id: "one"}, {Collection: "grants", Id: "two"}}

			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := client.Apply(requestCtx, connect.NewRequest(&flashlightv1.ApplyRequest{
					Operations: []*flashlightv1.Operation{putAbsent(keys[0], body), putAbsent(keys[1], body)},
				}))
				result <- err
			}()

			serverCtx := awaitApplyEvent(t, ctx, observed.started, "request to reach the store")
			if tc.wantCommits != 0 {
				awaitApplyEvent(t, ctx, commitStarted, "storage commit to start")
			}
			cancel()
			if err := awaitApplyEvent(t, ctx, result, "client cancellation"); connect.CodeOf(err) != connect.CodeCanceled {
				t.Fatalf("Apply returned %v, want canceled", err)
			}
			awaitApplyEvent(t, ctx, serverCtx.Done(), "server request cancellation")
			if tc.wantCommits != 0 {
				release()
			}
			storeErr := awaitApplyEvent(t, ctx, observed.finished, "store Apply to finish")
			release()
			if tc.wantCommits == 0 && !errors.Is(storeErr, context.Canceled) {
				t.Fatalf("store Apply returned %v, want canceled", storeErr)
			}
			if tc.wantCommits != 0 && storeErr != nil {
				t.Fatalf("store Apply returned %v after commit", storeErr)
			}

			for _, key := range keys {
				response, err := client.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
				if tc.wantCommits == 0 {
					if connect.CodeOf(err) != connect.CodeNotFound {
						t.Fatalf("Get %v returned %v, %v, want not found", key, response, err)
					}
					continue
				}
				if err != nil {
					t.Fatalf("Get %v: %v", key, err)
				}
				doc := response.Msg.GetDocument()
				if !proto.Equal(documenttest.Fields(doc), documenttest.Object(body)) || doc.GetUpdateTime().CheckValid() != nil || doc.GetCreateTime().CheckValid() != nil {
					t.Fatalf("unexpected reconciled document %v", doc)
				}
			}
			if got := commits.Load(); got != tc.wantCommits {
				t.Errorf("storage commit calls = %d, want %d", got, tc.wantCommits)
			}
			if got := observed.calls.Load(); got != 1 {
				t.Errorf("requests reaching Store.Apply = %d, want 1", got)
			}
		})
	}
}

type observedApplyStore struct {
	*Store
	started  chan context.Context
	finished chan error
	calls    atomic.Int32
}

func (s *observedApplyStore) Apply(ctx context.Context, operations []document.Operation) ([]document.UpdateTime, error) {
	if s.calls.Add(1) != 1 {
		return s.Store.Apply(ctx, operations)
	}
	s.started <- ctx
	updateTimes, err := s.Store.Apply(ctx, operations)
	s.finished <- err
	return updateTimes, err
}

func awaitApplyEvent[T any](t *testing.T, ctx context.Context, event <-chan T, action string) T {
	t.Helper()
	select {
	case result := <-event:
		return result
	case <-ctx.Done():
		t.Fatalf("waiting for %s: %v", action, ctx.Err())
		var zero T
		return zero
	}
}
