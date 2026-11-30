package tarpstore

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/documenttest"
	"google.golang.org/protobuf/proto"

	"github.com/anaregdesign/flashlight/server/internal/document"
	"github.com/anaregdesign/tarp"
)

func TestUpdateTimeChecksPreserveDocumentAndIndex(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "db")
	store := openIndexedTestStore(t, ctx, dir)
	if err := store.CreateIndex(ctx, fixtureIndex); err != nil {
		t.Fatal(err)
	}
	service := document.NewService(store)
	guard := document.Operation{Key: fixtureKey("guard"), Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(`{"status":"active","created":1}`)}
	grant := document.Operation{Key: document.Key{Collection: "grants", ID: "once"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object("{}")}
	before := mustApply(t, service, guard, grant)
	check := document.Operation{Key: guard.Key, Kind: document.Check, Precondition: matchingUpdateTime(before[0])}
	consume := document.Operation{Key: grant.Key, Kind: document.Delete, Precondition: matchingUpdateTime(before[1])}
	access := document.Operation{Key: document.Key{Collection: "tokens", ID: "access"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object("{}")}
	refresh := document.Operation{Key: document.Key{Collection: "tokens", ID: "refresh"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object("{}")}

	updateTimes := mustApply(t, service, access, check, consume, refresh)
	if len(updateTimes) != 2 {
		t.Fatalf("mixed Apply returned %d update times, want two Put update times", len(updateTimes))
	}
	for i, key := range []document.Key{access.Key, refresh.Key} {
		doc, err := service.Get(ctx, key)
		if err != nil || readDocumentTime(t, doc.GetUpdateTime()) != updateTimes[i] {
			t.Fatalf("Put %d returned a updateTime that disagreed with the stored update time: %v, %v", i, doc, err)
		}
	}
	if _, err := service.Get(ctx, grant.Key); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("grant remains after checked Apply: %v", err)
	}
	page := mustQuery(t, service, queryStatus("active"))
	if len(page.Documents) != 1 {
		t.Fatalf("guard is missing from its index: %v", page.Documents)
	}
	checked := page.Documents[0]
	if document.KeyFromProto(checked.GetKey()) != guard.Key || readDocumentTime(t, checked.GetUpdateTime()) != before[0] || !proto.Equal(readDocumentBody(t, checked), guard.Body) {
		t.Fatalf("checked document changed: %v", checked)
	}

	stats := store.Stats()
	if got := mustApply(t, service, check, document.Operation{
		Key: access.Key, Kind: document.Check, Precondition: matchingUpdateTime(updateTimes[0]),
	}); len(got) != 0 {
		t.Fatalf("check-only Apply returned %d update times", len(got))
	}
	if after := store.Stats(); after.WriteCommits != stats.WriteCommits || after.WrittenRecords != stats.WrittenRecords {
		t.Fatal("check-only Apply wrote to Tarp")
	}
	withBody := check
	withBody.Body = documenttest.Object("{}")
	if _, err := service.Apply(ctx, []document.Operation{withBody}); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("update time check with a body: %v", err)
	}
	if _, err := service.Apply(ctx, []document.Operation{check, replaceDocument(t, checked, "{}")}); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("update time check with a duplicate key: %v", err)
	}
}

func TestUpdateTimeCheckObservesEarlierCommitAndAbortsEntireBatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := openIndexedTestStore(t, ctx, t.TempDir())
	service := document.NewService(store)
	account := document.Operation{Key: document.Key{Collection: "accounts", ID: "user"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object(`{"active":true}`)}
	grant := document.Operation{Key: document.Key{Collection: "grants", ID: "once"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object("{}")}
	before := mustApply(t, service, account, grant)
	consume := document.Operation{Key: grant.Key, Kind: document.Delete, Precondition: matchingUpdateTime(before[1])}
	issue := document.Operation{Key: document.Key{Collection: "tokens", ID: "new"}, Kind: document.Put, Precondition: missingDocumentCondition(), Body: documenttest.Object("{}")}
	check := document.Operation{Key: account.Key, Kind: document.Check, Precondition: matchingUpdateTime(before[0])}

	committing := make(chan struct{})
	allowCommit := make(chan struct{})
	release := sync.OnceFunc(func() { close(allowCommit) })
	defer release()
	var commits atomic.Int32
	store.apply = func(batch *tarp.WriteBatch) error {
		if commits.Add(1) == 1 {
			close(committing)
			<-allowCommit
		}
		return store.db.Apply(batch)
	}
	updateResult := make(chan error, 1)
	go func() {
		_, err := service.Apply(ctx, []document.Operation{{
			Key: account.Key, Kind: document.Put, Precondition: matchingUpdateTime(before[0]), Body: documenttest.Object(`{"active":false}`),
		}})
		updateResult <- err
	}()
	awaitApplyEvent(t, ctx, committing, "account update to reach the commit boundary")

	checking := make(chan struct{})
	checkContext := notifyingApplyContext{Context: ctx, notify: sync.OnceFunc(func() { close(checking) })}
	checkResult := make(chan error, 1)
	go func() {
		_, err := service.Apply(checkContext, []document.Operation{consume, issue, check})
		checkResult <- err
	}()
	awaitApplyEvent(t, ctx, checking, "checked Apply to enter the mutation gate")
	release()
	if err := awaitApplyEvent(t, ctx, updateResult, "account update to finish"); err != nil {
		t.Fatal(err)
	}
	if err := awaitApplyEvent(t, ctx, checkResult, "checked Apply to finish"); !errors.Is(err, document.ErrConflict) {
		t.Fatalf("stale guard returned %v, want update time conflict", err)
	}

	check.Key = document.Key{Collection: "clients", ID: "missing"}
	if _, err := service.Apply(ctx, []document.Operation{consume, issue, check}); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("missing guard returned %v, want document not found", err)
	}
	if doc, err := service.Get(ctx, grant.Key); err != nil || readDocumentTime(t, doc.GetUpdateTime()) != before[1] {
		t.Fatalf("aborted Apply changed the one-time grant: %v, %v", doc, err)
	}
	if _, err := service.Get(ctx, issue.Key); !errors.Is(err, document.ErrNotFound) {
		t.Fatalf("aborted Apply inserted token state: %v", err)
	}
	if n := commits.Load(); n != 1 {
		t.Fatalf("storage commits = %d, want only the account update", n)
	}
}

type notifyingApplyContext struct {
	context.Context
	notify func()
}

func (ctx notifyingApplyContext) Done() <-chan struct{} {
	ctx.notify()
	return ctx.Context.Done()
}
