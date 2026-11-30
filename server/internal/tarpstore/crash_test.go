package tarpstore

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/v1/flashlightv1connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/flashlight/server/internal/metrics"
	"github.com/anaregdesign/tarp"
)

func TestBatchRecoveryAfterProcessCrash(t *testing.T) {
	const body = ` {"retained":12345678901234567890,"state":"active"} `
	keys := []*flashlightv1.DocumentKey{{Collection: "accounts", Id: "one"}, {Collection: "grants", Id: "two"}}
	for _, stage := range []string{"before commit", "after commit", "after acknowledgement"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			dir := t.TempDir()
			initial := openIndexedTestStore(t, ctx, dir)
			for _, key := range keys {
				if err := initial.CreateIndex(ctx, document.IndexDefinition{
					Collection: key.GetCollection(), Name: "state",
					Fields: []document.IndexField{{Path: []string{"state"}, Type: document.StringField}},
				}); err != nil {
					t.Fatal(err)
				}
			}
			closeIndexedTestStore(t, initial)
			process, events := startCrashProcess(t, ctx, dir, stage)
			url := strings.TrimPrefix(readCrashEvent(t, ctx, events), "ready ")
			if !strings.HasPrefix(url, "http://127.0.0.1:") {
				t.Fatalf("unexpected process listener %q", url)
			}
			client := flashlightv1connect.NewDocumentServiceClient(http.DefaultClient, url)
			request := connect.NewRequest(&flashlightv1.ApplyRequest{Operations: []*flashlightv1.Operation{
				putAbsent(keys[0], body), putAbsent(keys[1], body),
			}})
			var acknowledged []*timestamppb.Timestamp
			var interrupted chan error
			if stage == "after acknowledgement" {
				response, err := client.Apply(ctx, request)
				if err != nil || len(response.Msg.GetUpdateTimes()) != len(keys) {
					t.Fatalf("Apply acknowledgement = %v, %v", response, err)
				}
				acknowledged = response.Msg.GetUpdateTimes()
			} else {
				interrupted = make(chan error, 1)
				go func() {
					_, err := client.Apply(ctx, request)
					interrupted <- err
				}()
				if event := readCrashEvent(t, ctx, events); event != stage {
					t.Fatalf("child reached %q, want %q", event, stage)
				}
			}
			if err := process.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := process.Wait(); err == nil {
				t.Fatal("killed process exited successfully")
			}
			if interrupted != nil {
				select {
				case err := <-interrupted:
					if err == nil {
						t.Fatal("interrupted Apply returned an acknowledgement")
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			store, err := (Options{}).OpenExistingWithObserver(ctx, dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			}()
			server := httptest.NewServer(testHandler(store, metrics.New()))
			defer server.Close()
			recovered := flashlightv1connect.NewDocumentServiceClient(server.Client(), server.URL)
			for i, key := range keys {
				query, queryErr := recovered.Query(ctx, connect.NewRequest(&flashlightv1.QueryRequest{
					Collection: key.GetCollection(), Index: "state",
					EqualPrefix: []*flashlightv1.Scalar{{Value: &flashlightv1.Scalar_StringValue{StringValue: "active"}}},
				}))
				if queryErr != nil {
					t.Fatal(queryErr)
				}
				response, err := recovered.Get(ctx, connect.NewRequest(&flashlightv1.GetRequest{Key: key}))
				if stage == "before commit" {
					if len(query.Msg.GetDocuments()) != 0 {
						t.Fatal("index entry survived before its document committed")
					}
					if connect.CodeOf(err) != connect.CodeNotFound {
						t.Fatalf("Get %v after pre-commit crash = %v, %v", key, response, err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				doc := response.Msg.GetDocument()
				if !proto.Equal(documenttest.Fields(doc), documenttest.Object(body)) || doc.GetUpdateTime().CheckValid() != nil || doc.GetCreateTime().CheckValid() != nil {
					t.Fatalf("recovered document %v = %v", key, doc)
				}
				indexed := query.Msg.GetDocuments()
				if len(indexed) != 1 || indexed[0].GetKey().GetId() != key.GetId() ||
					!proto.Equal(indexed[0].GetUpdateTime(), doc.GetUpdateTime()) || !proto.Equal(documenttest.Fields(indexed[0]), documenttest.Fields(doc)) {
					t.Fatalf("recovered index does not point to the recovered document: %v", indexed)
				}
				if acknowledged != nil && !proto.Equal(doc.GetUpdateTime(), acknowledged[i]) {
					t.Fatalf("recovered update time %v, acknowledged %v", doc.GetUpdateTime(), acknowledged[i])
				}
			}
		})
	}
}

func startCrashProcess(t *testing.T, ctx context.Context, dir, stage string) (*exec.Cmd, <-chan string) {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, path, "-test.run=^TestApplyCrashProcess$")
	cmd.Env = append(os.Environ(), "FLASHLIGHT_CRASH_TEST_DIR="+dir, "FLASHLIGHT_CRASH_TEST_STAGE="+stage)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	events := make(chan string, 4)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			select {
			case events <- scanner.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	return cmd, events
}

func readCrashEvent(t *testing.T, ctx context.Context, events <-chan string) string {
	t.Helper()
	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("child exited before reporting its stage")
		}
		return event
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return ""
	}
}

func TestApplyCrashProcess(t *testing.T) {
	dir := os.Getenv("FLASHLIGHT_CRASH_TEST_DIR")
	if dir == "" {
		return
	}
	store, err := (Options{}).OpenExistingWithObserver(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	stage := os.Getenv("FLASHLIGHT_CRASH_TEST_STAGE")
	store.apply = func(batch *tarp.WriteBatch) error {
		if stage == "before commit" {
			fmt.Println(stage)
			select {}
		}
		if err := store.db.Apply(batch); err != nil {
			return err
		}
		if stage == "after commit" {
			fmt.Println(stage)
			select {}
		}
		return nil
	}
	server := httptest.NewServer(testHandler(store, metrics.New()))
	fmt.Println("ready", server.URL)
	select {}
}
