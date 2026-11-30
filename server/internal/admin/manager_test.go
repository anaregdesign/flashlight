package admin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

const (
	actor        = "spiffe://flashlight.test/operators/one"
	anotherActor = "spiffe://flashlight.test/operators/two"
)

type testBackend struct {
	backup      func(context.Context, string) error
	verify      func(context.Context, string) (BackupInfo, error)
	compact     func(context.Context) (CompactionResult, error)
	createIndex func(context.Context, document.IndexDefinition) error
	rebuild     func(context.Context, string, string) error
	dropIndex   func(context.Context, string, string) error
}

func (b testBackend) Backup(ctx context.Context, path string) error {
	return b.backup(ctx, path)
}
func (b testBackend) VerifyBackup(ctx context.Context, path string) (BackupInfo, error) {
	return b.verify(ctx, path)
}
func (b testBackend) Compact(ctx context.Context) (CompactionResult, error) {
	return b.compact(ctx)
}
func (b testBackend) CreateIndex(ctx context.Context, index document.IndexDefinition) error {
	return b.createIndex(ctx, index)
}
func (b testBackend) RebuildIndex(ctx context.Context, collection, name string) error {
	return b.rebuild(ctx, collection, name)
}
func (b testBackend) DropIndex(ctx context.Context, collection, name string) error {
	return b.dropIndex(ctx, collection, name)
}

func openTestManager(t *testing.T, dir string, backend Backend) *Manager {
	t.Helper()
	manager, err := Open(dir, backend)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	return manager
}

func startTestOperation(t *testing.T, m *Manager, kind Kind, id, backup, actor string) Operation {
	t.Helper()
	op, err := m.Start(t.Context(), kind, id, backup, actor)
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func waitTestOperation(t *testing.T, m *Manager, id string) Operation {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		op, err := m.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State != StateRunning {
			return op
		}
		select {
		case <-ctx.Done():
			t.Fatal("operation did not finish")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

type observedWaitContext struct {
	context.Context
	observe func()
}

func (ctx observedWaitContext) Done() <-chan struct{} {
	ctx.observe()
	return ctx.Context.Done()
}

func TestStartCancellationAndIndependentAcceptedJob(t *testing.T) {
	release := make(chan struct{})
	var workerRuns atomic.Int32
	m := openTestManager(t, t.TempDir(), testBackend{
		compact: func(ctx context.Context) (CompactionResult, error) {
			workerRuns.Add(1)
			select {
			case <-ctx.Done():
				return CompactionResult{}, ctx.Err()
			case <-release:
				return CompactionResult{}, nil
			}
		},
	})

	const requestID = "cancel-and-retry"
	func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		waiting := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ctx = observedWaitContext{Context: ctx, observe: sync.OnceFunc(func() { close(waiting) })}
		result := make(chan error, 1)
		go func() {
			_, err := m.Start(ctx, KindCompaction, requestID, "", actor)
			result <- err
		}()
		select {
		case <-waiting:
		case <-time.After(5 * time.Second):
			t.Fatal("start did not wait for the journal lock")
		}
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled admission returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("canceled start did not return while the journal lock was held")
		}
	}()
	entries, err := os.ReadDir(m.operationDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("canceled admission left journal entries: %v, %v", entries, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	admitted, err := m.Start(ctx, KindCompaction, requestID, "", actor)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	replayed := startTestOperation(t, m, KindCompaction, requestID, "", actor)
	if replayed.ID != admitted.ID {
		t.Fatalf("replay returned %s, want operation %s", replayed.ID, admitted.ID)
	}
	close(release)
	finished := waitTestOperation(t, m, admitted.ID)
	if finished.State != StateSucceeded || workerRuns.Load() != 1 {
		t.Fatalf("accepted operation completed as %s after %d executions", finished.State, workerRuns.Load())
	}
}

func TestWriteOperationCancellationKeepsPublishedRecord(t *testing.T) {
	dir := t.TempDir()
	original := Operation{ID: "record", State: StateRunning}
	if err := writeOperation(t.Context(), dir, original); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	update := Operation{ID: original.ID, State: StateSucceeded}
	if err := writeOperation(ctx, dir, update); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled journal update returned %v", err)
	}
	got, err := readOperation(filepath.Join(dir, original.ID+".json"))
	if err != nil || got.State != original.State {
		t.Fatalf("canceled update changed the published record: %v, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("canceled update left additional journal entries: %v, %v", entries, err)
	}
}

func TestMaintenanceBackupIdempotencyCatalogAndRestart(t *testing.T) {
	dir := t.TempDir()
	release := make(chan struct{})
	var started, checks atomic.Int32
	want := BackupInfo{Sequence: 128, LiveKeys: 10}
	backend := testBackend{
		backup: func(ctx context.Context, path string) error {
			started.Add(1)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
			}
			return os.Mkdir(path, 0700)
		},
		verify: func(context.Context, string) (BackupInfo, error) {
			checks.Add(1)
			return want, nil
		},
		compact: func(context.Context) (CompactionResult, error) {
			return CompactionResult{UnlinkedBytes: 3}, nil
		},
	}
	m := openTestManager(t, dir, backend)
	if other, err := Open(dir, backend); !errors.Is(err, ErrBusy) {
		if other != nil {
			_ = other.Close()
		}
		t.Fatalf("second ownership got %v, want busy", err)
	}
	first := startTestOperation(t, m, KindBackup, "first", "", actor)
	if first.BackupID != first.ID || first.State != StateRunning {
		t.Fatalf("unexpected backup acknowledgement %+v", first)
	}
	record, err := os.Stat(filepath.Join(dir, "operations", first.ID+".json"))
	if err != nil || record.Mode().Perm() != 0600 {
		t.Fatalf("record permissions %v, %v", record, err)
	}
	if backups, _, err := m.ListBackups(t.Context(), "", 1); err != nil || len(backups) != 0 {
		t.Fatalf("running backup was listed: %+v, %v", backups, err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			op, err := m.Start(t.Context(), KindBackup, "first", "", actor)
			if err != nil || op.ID != first.ID {
				t.Errorf("idempotent retry: %+v, %v", op, err)
			}
		})
	}
	wg.Wait()
	if _, err := m.Start(t.Context(), KindCompaction, "first", "", actor); !errors.Is(err, ErrConflict) {
		t.Fatalf("request ID conflict got %v", err)
	}
	if _, err := m.Start(t.Context(), KindCompaction, "first", "", anotherActor); !errors.Is(err, ErrBusy) {
		t.Fatalf("another actor's request during maintenance got %v", err)
	}
	close(release)
	finished := waitTestOperation(t, m, first.ID)
	if finished.State != StateSucceeded || finished.Backup == nil || finished.Backup.Info != want ||
		finished.Actor != actor || started.Load() != 1 || checks.Load() != 1 {
		t.Fatalf("unexpected verified job %+v, starts %d checks %d", finished, started.Load(), checks.Load())
	}
	finished.Backup.Info = BackupInfo{} // a caller cannot mutate the stored outcome
	if again, err := m.Get(t.Context(), first.ID); err != nil || again.Backup.Info != want {
		t.Fatalf("backup result was mutable: %+v, %v", again, err)
	}
	second := startTestOperation(t, m, KindCompaction, "first", "", anotherActor)
	if got := waitTestOperation(t, m, second.ID); got.State != StateSucceeded ||
		got.Compaction == nil || got.Compaction.UnlinkedBytes != 3 {
		t.Fatalf("unexpected compaction result %+v", got)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	m = openTestManager(t, dir, backend)
	retry := startTestOperation(t, m, KindBackup, "first", "", actor)
	if retry.ID != first.ID || retry.State != StateSucceeded || started.Load() != 1 {
		t.Fatalf("restart did not preserve idempotency: %+v", retry)
	}
	backups, next, err := m.ListBackups(t.Context(), "", 1)
	if err != nil || next != "" || len(backups) != 1 || backups[0].Info != want {
		t.Fatalf("backup catalog after restart: %+v, %q, %v", backups, next, err)
	}
	firstPage, cursor, err := m.List(t.Context(), "", 1)
	if err != nil || len(firstPage) != 1 || firstPage[0].ID != second.ID || cursor == "" {
		t.Fatalf("operation first page: %+v, %q, %v", firstPage, cursor, err)
	}
	tail, next, err := m.List(t.Context(), cursor, 1)
	if err != nil || len(tail) != 1 || tail[0].ID != first.ID || next != "" {
		t.Fatalf("operation last page: %+v, %q, %v", tail, next, err)
	}
	if err := os.Remove(filepath.Join(dir, "backups", first.BackupID)); err != nil {
		t.Fatal(err)
	}
	if backups, _, err := m.ListBackups(t.Context(), "", 1); err != nil || len(backups) != 0 {
		t.Fatalf("pruned archive was still listed: %+v, %v", backups, err)
	}
}

func TestIndexRequestPersistsOrderedDefinitionAndIdempotency(t *testing.T) {
	dir := t.TempDir()
	definition := document.IndexDefinition{
		Collection: "orders", Name: "by-customer-and-total",
		Fields: []document.IndexField{
			{Path: []string{"customer", "id"}, Type: document.StringField},
			{Path: []string{"total"}, Type: document.Int64Field},
		},
	}
	release := make(chan struct{})
	var executions atomic.Int32
	backend := testBackend{createIndex: func(ctx context.Context, index document.IndexDefinition) error {
		executions.Add(1)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			if !equalIndex(&index, &definition) {
				t.Errorf("backend received changed index: %+v", index)
			}
			return nil
		}
	}}
	m := openTestManager(t, dir, backend)
	input := copyIndex(&definition)
	started, err := m.StartIndex(t.Context(), KindCreateIndex, "create", *input, actor)
	if err != nil || started.State != StateRunning || !equalIndex(started.Index, &definition) {
		t.Fatalf("unexpected index acknowledgement: %+v, %v", started, err)
	}
	started.Index.Fields[1].Path[0] = "changed-result"
	input.Fields[0].Path[0] = "changed-input"
	retry, err := m.StartIndex(t.Context(), KindCreateIndex, "create", definition, actor)
	if err != nil || retry.ID != started.ID || !equalIndex(retry.Index, &definition) {
		t.Fatalf("unexpected index retry: %+v, %v", retry, err)
	}
	reordered := copyIndex(&definition)
	reordered.Fields[0], reordered.Fields[1] = reordered.Fields[1], reordered.Fields[0]
	if _, err := m.StartIndex(t.Context(), KindCreateIndex, "create", *reordered, actor); !errors.Is(err, ErrConflict) {
		t.Fatalf("reordered fields should conflict, got %v", err)
	}
	if _, err := m.Start(t.Context(), KindBackup, "create", "", actor); !errors.Is(err, ErrConflict) {
		t.Fatalf("same request ID for backup should conflict, got %v", err)
	}
	if _, err := m.Start(t.Context(), KindBackup, "backup", "", actor); !errors.Is(err, ErrBusy) {
		t.Fatalf("backup during index creation should be busy, got %v", err)
	}
	close(release)
	if result := waitTestOperation(t, m, started.ID); result.State != StateSucceeded || !equalIndex(result.Index, &definition) {
		t.Fatalf("unexpected terminal index record %+v", result)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = openTestManager(t, dir, backend)
	retry, err = m.StartIndex(t.Context(), KindCreateIndex, "create", definition, actor)
	if err != nil || retry.ID != started.ID || retry.State != StateSucceeded || executions.Load() != 1 {
		t.Fatalf("restarted index operation was not idempotent: %+v, %v", retry, err)
	}
}

func TestStoredOverlappingIndexRequestCanReopen(t *testing.T) {
	dir := t.TempDir()
	operationDir := filepath.Join(dir, "operations")
	if err := os.Mkdir(operationDir, 0700); err != nil {
		t.Fatal(err)
	}
	definition := document.IndexDefinition{
		Collection: "orders", Name: "by-customer",
		Fields: []document.IndexField{
			{Path: []string{"customer"}, Type: document.StringField},
			{Path: []string{"customer", "country"}, Type: document.StringField},
		},
	}
	op := Operation{
		ID: "0000000000000001-00000000000000000000000000000001", RequestID: "create",
		Actor: actor, Kind: KindCreateIndex, State: StateSucceeded, Index: &definition,
		StartedAt: time.Now().UTC(),
	}
	op.FinishedAt = op.StartedAt
	if err := writeOperation(t.Context(), operationDir, op); err != nil {
		t.Fatal(err)
	}
	m := openTestManager(t, dir, testBackend{})
	recovered, err := m.Get(t.Context(), op.ID)
	if err != nil || recovered.State != StateSucceeded || !equalIndex(recovered.Index, &definition) {
		t.Fatalf("stored index request after reopen: %+v, %v", recovered, err)
	}
	retry, err := m.StartIndex(t.Context(), KindCreateIndex, op.RequestID, definition, actor)
	if err != nil || retry.ID != op.ID || retry.State != StateSucceeded {
		t.Fatalf("replay stored index request: %+v, %v", retry, err)
	}
	if _, err := m.StartIndex(t.Context(), KindCreateIndex, "new-create", definition, actor); !errors.Is(err, document.ErrInvalidArgument) {
		t.Fatalf("admit new overlapping index request: %v", err)
	}
}

func TestLargestEscapedIndexRequestCanReopen(t *testing.T) {
	dir := t.TempDir()
	m := openTestManager(t, dir, testBackend{createIndex: func(context.Context, document.IndexDefinition) error { return nil }})
	definition := document.IndexDefinition{Collection: "orders", Name: "escaped"}
	for _, prefix := range []string{"<", ">", "&", "\x00"} {
		definition.Fields = append(definition.Fields, document.IndexField{
			Path: []string{strings.Repeat(prefix, document.MaxFieldPathBytes)}, Type: document.StringField,
		})
	}
	operator := strings.Repeat("<", 2048)
	started, err := m.StartIndex(t.Context(), KindCreateIndex, "large", definition, operator)
	if err != nil {
		t.Fatal(err)
	}
	waitTestOperation(t, m, started.ID)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = openTestManager(t, dir, testBackend{})
	result, err := m.Get(t.Context(), started.ID)
	if err != nil || result.State != StateSucceeded || !equalIndex(result.Index, &definition) {
		t.Fatalf("escaped index request did not survive restart: %v", err)
	}
}

func TestInterruptedBackupCanBeVerifiedWithoutReplay(t *testing.T) {
	dir := t.TempDir()
	id := "0000000000000001-00000000000000000000000000000001"
	operationDir := filepath.Join(dir, "operations")
	if err := os.Mkdir(operationDir, 0700); err != nil {
		t.Fatal(err)
	}
	startedAt := time.Now().Add(-time.Hour).UTC()
	if err := writeOperation(t.Context(), operationDir, Operation{
		ID: id, BackupID: id, Actor: actor, RequestID: "backup-id",
		Kind: KindBackup, State: StateRunning, StartedAt: startedAt,
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate the archive becoming durable before the job could record success.
	if err := os.MkdirAll(filepath.Join(dir, "backups", id), 0700); err != nil {
		t.Fatal(err)
	}
	var failVerification atomic.Bool
	m := openTestManager(t, dir, testBackend{
		verify: func(context.Context, string) (BackupInfo, error) {
			if failVerification.Load() {
				return BackupInfo{}, errors.New("archive path /private/store broken")
			}
			return BackupInfo{Sequence: 55, LiveKeys: 2}, nil
		},
	})
	retry := startTestOperation(t, m, KindBackup, "backup-id", "", actor)
	if retry.ID != id || retry.State != StateInterrupted || retry.ErrorCode != "server_restarted" {
		t.Fatalf("abandoned job was not preserved: %+v", retry)
	}
	persisted, err := readOperation(filepath.Join(operationDir, id+".json"))
	if err != nil || persisted.State != StateInterrupted {
		t.Fatalf("restart result was not recorded: %+v, %v", persisted, err)
	}
	if backups, _, err := m.ListBackups(t.Context(), "", 1); err != nil || len(backups) != 0 {
		t.Fatalf("unverified backup was listed: %+v, %v", backups, err)
	}
	verify := startTestOperation(t, m, KindVerifyBackup, "verify", id, actor)
	result := waitTestOperation(t, m, verify.ID)
	if result.State != StateSucceeded || result.Backup == nil ||
		!result.Backup.CreatedAt.Equal(startedAt) || result.Backup.Info.Sequence != 55 {
		t.Fatalf("archive verification failed: %+v", result)
	}
	failVerification.Store(true)
	verifyAgain := startTestOperation(t, m, KindVerifyBackup, "verify-again", id, actor)
	result = waitTestOperation(t, m, verifyAgain.ID)
	if result.State != StateFailed || result.ErrorCode != "operation_failed" {
		t.Fatalf("unexpected verify failure: %+v", result)
	}
	if backups, _, err := m.ListBackups(t.Context(), "", 1); err != nil || len(backups) != 0 {
		t.Fatalf("archive remained verified after a failed check: %+v, %v", backups, err)
	}
	data, err := os.ReadFile(filepath.Join(operationDir, verifyAgain.ID+".json"))
	if err != nil || strings.Contains(string(data), "/private/store") {
		t.Fatalf("journal leaked backend error: %s, %v", data, err)
	}
}

func TestUnknownPublicationPausesNewMutations(t *testing.T) {
	m := openTestManager(t, t.TempDir(), testBackend{
		compact: func(context.Context) (CompactionResult, error) {
			return CompactionResult{PinnedRetiredDataBytes: 42}, ErrUncertain
		},
	})
	op := startTestOperation(t, m, KindCompaction, "uncertain", "", actor)
	result := waitTestOperation(t, m, op.ID)
	if result.State != StateInterrupted || result.ErrorCode != "outcome_unknown" ||
		result.Compaction == nil || result.Compaction.PinnedRetiredDataBytes != 42 {
		t.Fatalf("unknown outcome lost: %+v", result)
	}
	if _, err := m.Start(t.Context(), KindBackup, "other", "", actor); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("new mutation after unknown outcome got %v", err)
	}
	retry := startTestOperation(t, m, KindCompaction, "uncertain", "", actor)
	if retry.ID != op.ID || retry.ErrorCode != "outcome_unknown" {
		t.Fatalf("unknown retry was not idempotent: %+v", retry)
	}
}

func TestTerminalPersistenceFailureDoesNotReportSuccess(t *testing.T) {
	dir := t.TempDir()
	operationDir, movedDir := filepath.Join(dir, "operations"), filepath.Join(dir, "staged")
	release := make(chan struct{})
	backend := testBackend{
		compact: func(ctx context.Context) (CompactionResult, error) {
			select {
			case <-ctx.Done():
				return CompactionResult{}, ctx.Err()
			case <-release:
			}
			return CompactionResult{UnlinkedBytes: 1}, nil
		},
	}
	m := openTestManager(t, dir, backend)
	op := startTestOperation(t, m, KindCompaction, "disk", "", actor)
	if err := os.Rename(operationDir, movedDir); err != nil {
		t.Fatal(err)
	}
	close(release)
	result := waitTestOperation(t, m, op.ID)
	if result.State != StateInterrupted || result.ErrorCode != "record_unavailable" || result.Compaction != nil {
		t.Fatalf("undurable result was reported: %+v", result)
	}
	if _, err := m.Start(t.Context(), KindCompaction, "later", "", actor); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("manager admitted work with broken journal: %v", err)
	}
	if err := m.Close(); err == nil {
		t.Fatal("close did not report the journal error")
	}
	if err := os.Rename(movedDir, operationDir); err != nil {
		t.Fatal(err)
	}
	m = openTestManager(t, dir, backend)
	result = startTestOperation(t, m, KindCompaction, "disk", "", actor)
	if result.ID != op.ID || result.State != StateInterrupted || result.ErrorCode != "server_restarted" {
		t.Fatalf("restart did not preserve the uncertain operation: %+v", result)
	}
}

func TestCloseCancelsAndJournalsRunningJob(t *testing.T) {
	dir := t.TempDir()
	backend := testBackend{
		compact: func(ctx context.Context) (CompactionResult, error) {
			<-ctx.Done()
			return CompactionResult{}, ctx.Err()
		},
	}
	m := openTestManager(t, dir, backend)
	op := startTestOperation(t, m, KindCompaction, "stop", "", actor)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = openTestManager(t, dir, backend)
	retry := startTestOperation(t, m, KindCompaction, "stop", "", actor)
	if retry.ID != op.ID || retry.State != StateInterrupted || retry.ErrorCode != "interrupted" {
		t.Fatalf("shutdown did not durably interrupt the job: %+v", retry)
	}
}

func TestUnsupportedJournalDoesNotModifyExistingRecords(t *testing.T) {
	dir := t.TempDir()
	operationDir := filepath.Join(dir, "operations")
	if err := os.Mkdir(operationDir, 0700); err != nil {
		t.Fatal(err)
	}
	id := "0000000000000001-00000000000000000000000000000001"
	if err := writeOperation(t.Context(), operationDir, Operation{
		ID: id, Actor: actor, RequestID: "first", Kind: KindCompaction,
		State: StateRunning, StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	unknown := "0000000000000002-00000000000000000000000000000002.json"
	if err := os.WriteFile(filepath.Join(operationDir, unknown), []byte(
		`{"version":2,"operation":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if m, err := Open(dir, testBackend{}); err == nil {
		_ = m.Close()
		t.Fatal("unsupported journal version was accepted")
	}
	op, err := readOperation(filepath.Join(operationDir, id+".json"))
	if err != nil || op.State != StateRunning {
		t.Fatalf("record modified before rejecting the journal: %+v, %v", op, err)
	}
}
