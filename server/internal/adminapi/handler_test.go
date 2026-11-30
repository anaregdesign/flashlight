package adminapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/admin/v1/adminv1connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
	"google.golang.org/protobuf/proto"
)

func TestReadProcedures(t *testing.T) {
	readProcedures := []string{
		adminv1connect.AdminServiceGetServerStatusProcedure,
		adminv1connect.AdminServiceListIndexesProcedure,
		adminv1connect.AdminServiceListBackupsProcedure,
		adminv1connect.AdminServiceGetOperationProcedure,
		adminv1connect.AdminServiceListOperationsProcedure,
	}
	for _, procedure := range readProcedures {
		if !IsReadProcedure(procedure) || IsReadProcedure(procedure+"/") {
			t.Errorf("procedure classification for %q must be exact", procedure)
		}
	}
	writeProcedures := []string{
		adminv1connect.AdminServiceStartIndexCreationProcedure,
		adminv1connect.AdminServiceStartIndexRebuildProcedure,
		adminv1connect.AdminServiceStartIndexDropProcedure,
		adminv1connect.AdminServiceStartBackupProcedure,
		adminv1connect.AdminServiceStartBackupVerificationProcedure,
		adminv1connect.AdminServiceStartCompactionProcedure,
		"/flashlight.admin.v1.AdminService/UnrecognizedMethod",
	}
	for _, procedure := range writeProcedures {
		if IsReadProcedure(procedure) {
			t.Errorf("procedure %q must require an operator", procedure)
		}
	}
}

func TestAdminRPCContracts(t *testing.T) {
	for _, format := range []struct {
		name    string
		options []connect.ClientOption
	}{
		{name: "Protobuf"},
		{name: "JSON", options: []connect.ClientOption{connect.WithProtoJSON()}},
	} {
		t.Run(format.name, func(t *testing.T) {
			t.Run("status and index paging", func(t *testing.T) { testStatusAndIndexPaging(t, format.options) })
			t.Run("operator identity", func(t *testing.T) { testMutationRequiresTrustedActor(t, format.options) })
			t.Run("backups and operations", func(t *testing.T) { testBackupAndOperationRPCs(t, format.options) })
			t.Run("index operations", func(t *testing.T) { testIndexOperations(t, format.options) })
			t.Run("compaction interrupted at runtime", func(t *testing.T) {
				testCompactionInterruptedAtRuntime(t, format.options)
			})
		})
	}
}

func testStatusAndIndexPaging(t *testing.T, options []connect.ClientOption) {
	const collection = "orders"
	storage := testStorage{
		status: admin.StorageStatus{
			Fenced: true, AvailableBytes: 4096, PendingReclaimDataBytes: 512,
			CompactionDeferredReason: "pinned",
		},
		indexes: []document.IndexDefinition{
			{Collection: collection, Name: "customer", Fields: []document.IndexField{{Path: []string{"customer"}, Type: document.StringField}}},
			{Collection: collection, Name: "price", Fields: []document.IndexField{{Path: []string{"price"}, Type: document.Int64Field}}},
			{Collection: "products", Name: "price", Fields: []document.IndexField{{Path: []string{"price"}, Type: document.Int64Field}}},
		},
	}
	client := testClient(t, nil, storage, "", options...)
	status, err := client.GetServerStatus(t.Context(), connect.NewRequest(&adminv1.GetServerStatusRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if !status.Msg.GetFenced() || status.Msg.GetAvailableBytes() != 4096 ||
		status.Msg.GetPendingReclaimDataBytes() != 512 || status.Msg.GetCompactionDeferredReason() != "pinned" {
		t.Fatalf("unexpected status: %v", status.Msg)
	}
	page, err := client.ListIndexes(t.Context(), connect.NewRequest(&adminv1.ListIndexesRequest{Collection: collection, PageSize: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if indexes := page.Msg.GetIndexes(); len(indexes) != 1 || indexes[0].GetName() != "customer" ||
		!proto.Equal(indexes[0].GetFields()[0].GetPath(), path("customer")) ||
		indexes[0].GetFields()[0].GetType() != adminv1.IndexFieldType_INDEX_FIELD_TYPE_STRING || page.Msg.GetNextPageToken() == "" {
		t.Fatalf("unexpected first page: %v", page.Msg)
	}
	token := page.Msg.GetNextPageToken()
	page, err = client.ListIndexes(t.Context(), connect.NewRequest(&adminv1.ListIndexesRequest{Collection: collection, PageSize: 1, PageToken: token}))
	if err != nil {
		t.Fatal(err)
	}
	if indexes := page.Msg.GetIndexes(); len(indexes) != 1 || indexes[0].GetName() != "price" || page.Msg.GetNextPageToken() != "" {
		t.Fatalf("unexpected final page: %v", page.Msg)
	}
	for _, request := range []*adminv1.ListIndexesRequest{
		{Collection: "products", PageToken: token},
		{Collection: "orders", PageToken: "bad token"},
		{Collection: "orders", PageSize: 101},
	} {
		if _, err := client.ListIndexes(t.Context(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("expected invalid argument for %v, got %v", request, err)
		}
	}
}

func testMutationRequiresTrustedActor(t *testing.T, options []connect.ClientOption) {
	client := testClient(t, nil, testStorage{}, "", options...)
	req := connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-1"})
	req.Header().Set("X-Flashlight-Actor", "spiffe://flashlight/operator")
	if _, err := client.StartBackup(t.Context(), req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("expected permission denied, got %v", err)
	}
	index := connect.NewRequest(&adminv1.StartIndexCreationRequest{RequestId: "create-1"})
	index.Header().Set("X-Flashlight-Actor", "spiffe://flashlight/operator")
	if _, err := client.StartIndexCreation(t.Context(), index); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("expected permission denied for index creation, got %v", err)
	}
}

func testBackupAndOperationRPCs(t *testing.T, options []connect.ClientOption) {
	const actor = "spiffe://flashlight/operator"
	const missingID = "0000000000000000-00000000000000000000000000000000"
	client := testClient(t, testManager(t, testBackend{}), testStorage{}, actor, options...)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := client.StartBackup(ctx, connect.NewRequest(&adminv1.StartBackupRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing backup request ID: %v", err)
	}
	started, err := client.StartBackup(ctx, connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-1"}))
	if err != nil {
		t.Fatal(err)
	}
	operation := started.Msg.GetOperation()
	if operation.GetActor() != actor || operation.GetId() == "" || operation.GetBackupId() == "" ||
		operation.GetState() != adminv1.OperationState_OPERATION_STATE_RUNNING || operation.GetFinishedAt() != nil {
		t.Fatalf("unexpected accepted operation: %v", operation)
	}
	operation = waitOperation(t, client, operation.GetId())
	backup := operation.GetBackup()
	if operation.GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED || operation.GetFinishedAt() == nil ||
		backup.GetId() != operation.GetBackupId() || backup.GetCommittedSequence() != 123 || backup.GetLiveKeys() != 10 ||
		backup.GetVerifiedAt() == nil {
		t.Fatalf("unexpected completed operation: %v", operation)
	}
	retried, err := client.StartBackup(ctx, connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-1"}))
	if err != nil || retried.Msg.GetOperation().GetId() != operation.GetId() {
		t.Fatalf("retry should refer to operation %q, got %v, %v", operation.GetId(), retried, err)
	}
	if _, err := client.StartBackupVerification(ctx, connect.NewRequest(&adminv1.StartBackupVerificationRequest{
		RequestId: "verify-1", BackupId: missingID,
	})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown backup: %v", err)
	}
	verification, err := client.StartBackupVerification(ctx, connect.NewRequest(&adminv1.StartBackupVerificationRequest{
		RequestId: "verify-1", BackupId: backup.GetId(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	verified := waitOperation(t, client, verification.Msg.GetOperation().GetId())
	if verified.GetKind() != adminv1.OperationKind_OPERATION_KIND_VERIFY_BACKUP ||
		verified.GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED ||
		verified.GetBackup().GetId() != backup.GetId() || !proto.Equal(verified.GetBackup().GetCreatedAt(), backup.GetCreatedAt()) {
		t.Fatalf("unexpected verification result: %v", verified)
	}
	second, err := client.StartBackup(ctx, connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-2"}))
	if err != nil {
		t.Fatal(err)
	}
	secondBackup := waitOperation(t, client, second.Msg.GetOperation().GetId()).GetBackup()
	page, err := client.ListBackups(ctx, connect.NewRequest(&adminv1.ListBackupsRequest{PageSize: 1}))
	if err != nil || len(page.Msg.GetBackups()) != 1 || !proto.Equal(page.Msg.GetBackups()[0], secondBackup) || page.Msg.GetNextPageToken() == "" {
		t.Fatalf("first backup page: %v, %v", page, err)
	}
	page, err = client.ListBackups(ctx, connect.NewRequest(&adminv1.ListBackupsRequest{PageSize: 1, PageToken: page.Msg.GetNextPageToken()}))
	if err != nil || len(page.Msg.GetBackups()) != 1 || !proto.Equal(page.Msg.GetBackups()[0], verified.GetBackup()) || page.Msg.GetNextPageToken() != "" {
		t.Fatalf("final backup page: %v, %v", page, err)
	}
	if _, err := client.ListBackups(ctx, connect.NewRequest(&adminv1.ListBackupsRequest{PageToken: "bad token"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("malformed backup page token: %v", err)
	}
	if _, err := client.GetOperation(ctx, connect.NewRequest(&adminv1.GetOperationRequest{OperationId: missingID})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown operation: %v", err)
	}
	operations, err := client.ListOperations(ctx, connect.NewRequest(&adminv1.ListOperationsRequest{PageSize: 1}))
	if err != nil || len(operations.Msg.GetOperations()) != 1 || operations.Msg.GetOperations()[0].GetId() != secondBackup.GetId() || operations.Msg.GetNextPageToken() == "" {
		t.Fatalf("first operation page: %v, %v", operations, err)
	}
	operations, err = client.ListOperations(ctx, connect.NewRequest(&adminv1.ListOperationsRequest{PageToken: operations.Msg.GetNextPageToken()}))
	if err != nil || len(operations.Msg.GetOperations()) != 2 || !proto.Equal(operations.Msg.GetOperations()[0], verified) ||
		!proto.Equal(operations.Msg.GetOperations()[1], operation) || operations.Msg.GetNextPageToken() != "" {
		t.Fatalf("final operation page: %v, %v", operations, err)
	}
	if _, err := client.ListOperations(ctx, connect.NewRequest(&adminv1.ListOperationsRequest{PageSize: 101})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("oversized operation page: %v", err)
	}
	if _, err := client.StartCompaction(ctx, connect.NewRequest(&adminv1.StartCompactionRequest{RequestId: "backup-1"})); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("request ID reused across operation kinds: %v", err)
	}
	compaction, err := client.StartCompaction(ctx, connect.NewRequest(&adminv1.StartCompactionRequest{RequestId: "compact-1"}))
	if err != nil {
		t.Fatal(err)
	}
	compacted := waitOperation(t, client, compaction.Msg.GetOperation().GetId())
	if compacted.GetKind() != adminv1.OperationKind_OPERATION_KIND_COMPACTION ||
		compacted.GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED ||
		compacted.GetCompaction().GetUnlinkedBytes() != 128 || compacted.GetCompaction().GetPinnedRetiredDataBytes() != 256 {
		t.Fatalf("unexpected compaction result: %v", compacted)
	}
}

func testIndexOperations(t *testing.T, options []connect.ClientOption) {
	const actor = "spiffe://flashlight/operator"
	client := testClient(t, testManager(t, testBackend{}), testStorage{}, actor, options...)
	ctx := t.Context()
	create := &adminv1.StartIndexCreationRequest{
		RequestId: "create-1",
		Index: &adminv1.IndexDefinition{
			Collection: "orders", Name: "customer-total",
			Fields: []*adminv1.IndexField{
				{Path: path("customer", "id"), Type: adminv1.IndexFieldType_INDEX_FIELD_TYPE_STRING},
				{Path: path("customer", "country"), Type: adminv1.IndexFieldType_INDEX_FIELD_TYPE_INT64},
				{Path: path("customer.country"), Type: adminv1.IndexFieldType_INDEX_FIELD_TYPE_NULL},
				{Path: path(strings.Repeat(".", document.MaxFieldPathBytes)), Type: adminv1.IndexFieldType_INDEX_FIELD_TYPE_BOOL},
			},
		},
	}
	invalid := proto.CloneOf(create)
	invalid.Index.Fields[0].Type = adminv1.IndexFieldType(123)
	if _, err := client.StartIndexCreation(ctx, connect.NewRequest(invalid)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown index field type gave %v", err)
	}
	for _, tc := range []struct {
		name          string
		first, second *flashlightv1.FieldPath
		code          connect.Code
	}{
		{name: "ancestor first", first: path("customer"), second: path("customer", "country"), code: connect.CodeInvalidArgument},
		{name: "descendant first", first: path("customer", "country"), second: path("customer"), code: connect.CodeInvalidArgument},
		{name: "duplicate", first: path("customer", "country"), second: path("customer", "country"), code: connect.CodeInvalidArgument},
		{name: "missing path", first: nil, second: path("customer"), code: connect.CodeInvalidArgument},
		{name: "empty path", first: path(), second: path("customer"), code: connect.CodeInvalidArgument},
		{name: "path too long", first: path(strings.Repeat("界", 342)), second: path("customer"), code: connect.CodeResourceExhausted},
		{name: "path too deep", first: path(make([]string, document.MaxValueDepth+1)...), second: path("customer"), code: connect.CodeResourceExhausted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := proto.CloneOf(create)
			request.Index.Fields = request.Index.Fields[:2]
			request.Index.Fields[0].Path = tc.first
			request.Index.Fields[1].Path = tc.second
			if _, err := client.StartIndexCreation(ctx, connect.NewRequest(request)); connect.CodeOf(err) != tc.code {
				t.Fatalf("StartIndexCreation: got %v, want %v", err, tc.code)
			}
		})
	}
	created, err := client.StartIndexCreation(ctx, connect.NewRequest(create))
	if err != nil {
		t.Fatal(err)
	}
	op := waitOperation(t, client, created.Msg.GetOperation().GetId())
	if op.GetActor() != actor || op.GetKind() != adminv1.OperationKind_OPERATION_KIND_CREATE_INDEX ||
		op.GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED || !proto.Equal(op.GetIndex(), create.GetIndex()) {
		t.Fatalf("unexpected creation result: %v", op)
	}
	if _, err := client.StartIndexRebuild(ctx, connect.NewRequest(&adminv1.StartIndexRebuildRequest{
		RequestId: "rebuild-1", Collection: "orders",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing rebuild index name: %v", err)
	}
	rebuilt, err := client.StartIndexRebuild(ctx, connect.NewRequest(&adminv1.StartIndexRebuildRequest{
		RequestId: "rebuild-1", Collection: "orders", Name: "customer-total",
	}))
	if err != nil {
		t.Fatal(err)
	}
	op = waitOperation(t, client, rebuilt.Msg.GetOperation().GetId())
	target := &adminv1.IndexDefinition{Collection: "orders", Name: "customer-total"}
	if op.GetKind() != adminv1.OperationKind_OPERATION_KIND_REBUILD_INDEX ||
		op.GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED || !proto.Equal(op.GetIndex(), target) {
		t.Fatalf("unexpected rebuild result: %v", op)
	}
	if _, err := client.StartIndexDrop(ctx, connect.NewRequest(&adminv1.StartIndexDropRequest{
		RequestId: "drop-1", Name: "customer-total",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing drop collection: %v", err)
	}
	dropped, err := client.StartIndexDrop(ctx, connect.NewRequest(&adminv1.StartIndexDropRequest{
		RequestId: "drop-1", Collection: "orders", Name: "customer-total",
	}))
	if err != nil {
		t.Fatal(err)
	}
	op = waitOperation(t, client, dropped.Msg.GetOperation().GetId())
	if op.GetKind() != adminv1.OperationKind_OPERATION_KIND_DROP_INDEX ||
		op.GetState() != adminv1.OperationState_OPERATION_STATE_SUCCEEDED || !proto.Equal(op.GetIndex(), target) {
		t.Fatalf("unexpected drop result: %v", op)
	}
	missing, err := client.StartIndexDrop(ctx, connect.NewRequest(&adminv1.StartIndexDropRequest{
		RequestId: "drop-2", Collection: "orders", Name: "missing",
	}))
	if err != nil {
		t.Fatal(err)
	}
	op = waitOperation(t, client, missing.Msg.GetOperation().GetId())
	if op.GetKind() != adminv1.OperationKind_OPERATION_KIND_DROP_INDEX ||
		op.GetState() != adminv1.OperationState_OPERATION_STATE_FAILED || op.GetErrorCode() != "index_not_found" ||
		!proto.Equal(op.GetIndex(), &adminv1.IndexDefinition{Collection: "orders", Name: "missing"}) {
		t.Fatalf("unexpected missing index drop result: %v", op)
	}
}

func testCompactionInterruptedAtRuntime(t *testing.T, options []connect.ClientOption) {
	manager := testManager(t, testBackend{compactError: admin.ErrUncertain})
	client := testClient(t, manager, testStorage{}, "spiffe://flashlight/operator", options...)
	request := &adminv1.StartCompactionRequest{RequestId: "first"}
	started, err := client.StartCompaction(t.Context(), connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	operation := waitOperation(t, client, started.Msg.GetOperation().GetId())
	if operation.GetState() != adminv1.OperationState_OPERATION_STATE_INTERRUPTED || operation.GetErrorCode() != "outcome_unknown" ||
		operation.GetFinishedAt() == nil || operation.GetCompaction() != nil {
		t.Fatalf("unexpected interrupted operation: %v", operation)
	}
	retried, err := client.StartCompaction(t.Context(), connect.NewRequest(request))
	if err != nil || !proto.Equal(retried.Msg.GetOperation(), operation) {
		t.Fatalf("replayed interrupted operation: %v, %v", retried, err)
	}
	if _, err := client.StartCompaction(t.Context(), connect.NewRequest(&adminv1.StartCompactionRequest{RequestId: "new"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("new operation after unknown publication: %v", err)
	}
}

func path(segments ...string) *flashlightv1.FieldPath {
	return &flashlightv1.FieldPath{Segments: segments}
}

func waitOperation(t *testing.T, client adminv1connect.AdminServiceClient, id string) *adminv1.Operation {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		updated, err := client.GetOperation(ctx, connect.NewRequest(&adminv1.GetOperationRequest{OperationId: id}))
		if err != nil {
			t.Fatal(err)
		}
		if op := updated.Msg.GetOperation(); op.GetState() != adminv1.OperationState_OPERATION_STATE_RUNNING {
			return op
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestStartUsesRequestContextForAdmission(t *testing.T) {
	manager := testManager(t, testBackend{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := &handler{manager: manager, actor: func(context.Context) string {
		cancel()
		return "spiffe://example.test/operators/canceled"
	}}
	_, err := h.start(ctx, admin.KindCompaction, "canceled", "")
	if connect.CodeOf(err) != connect.CodeCanceled {
		t.Fatalf("start returned %v, want canceled", err)
	}
	operations, _, err := manager.List(t.Context(), "", 1)
	if err != nil || len(operations) != 0 {
		t.Fatalf("canceled request admitted operations: %v, %v", operations, err)
	}
}

func TestAdminReadDeadlinesWhileJournalIsLocked(t *testing.T) {
	const actor = "spiffe://flashlight/operator"
	manager := testManager(t, testBackend{})
	locked := make(chan struct{})
	release := make(chan struct{})
	admitted := make(chan error, 1)
	admissionCtx := journalHoldContext{
		Context: t.Context(),
		wait: sync.OnceFunc(func() {
			close(locked)
			<-release
		}),
	}
	go func() {
		_, err := manager.Start(admissionCtx, admin.KindCompaction, "hold-journal", "", actor)
		admitted <- err
	}()
	defer func() {
		close(release)
		if err := <-admitted; err != nil {
			t.Errorf("release journal admission: %v", err)
		}
	}()
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		t.Fatal("admission did not take the journal lock")
	}

	_, handler := NewHandler(manager, testStorage{}, func(context.Context) string { return actor })
	for _, read := range []struct {
		procedure string
		payload   string
	}{
		{adminv1connect.AdminServiceGetOperationProcedure, `{"operationId":"0000000000000000-00000000000000000000000000000000"}`},
		{adminv1connect.AdminServiceListOperationsProcedure, `{}`},
		{adminv1connect.AdminServiceListBackupsProcedure, `{}`},
	} {
		t.Run(read.procedure, func(t *testing.T) {
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, read.procedure, strings.NewReader(read.payload))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Connect-Protocol-Version", "1")
			request.Header.Set("Connect-Timeout-Ms", "20")
			response := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				handler.ServeHTTP(response, request)
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("read did not return before releasing the journal lock")
			}
			if response.Code != http.StatusGatewayTimeout || !strings.Contains(response.Body.String(), `"code":"deadline_exceeded"`) {
				t.Fatalf("read returned HTTP %d, %s, want deadline_exceeded", response.Code, response.Body)
			}
		})
	}
}

type journalHoldContext struct {
	context.Context
	wait func()
}

func (c journalHoldContext) Err() error {
	// Admission checks Err after taking the journal lock.
	c.wait()
	return c.Context.Err()
}

func TestInternalErrorsDoNotExposePaths(t *testing.T) {
	err := rpcError(errors.New("/var/lib/flashlight/private/archive"))
	if err.Code() != connect.CodeInternal || err.Message() != "internal maintenance error" {
		t.Fatalf("unexpected error: %v", err)
	}
}

type testStorage struct {
	status  admin.StorageStatus
	indexes []document.IndexDefinition
}

func (s testStorage) AdminStatus() admin.StorageStatus { return s.status }

func (s testStorage) AdminListIndexes(collection, afterCollection, afterName string, limit int) []document.IndexDefinition {
	var result []document.IndexDefinition
	for _, index := range s.indexes {
		if (collection == "" || index.Collection == collection) &&
			(index.Collection > afterCollection || (index.Collection == afterCollection && index.Name > afterName)) {
			result = append(result, index)
			if len(result) == limit {
				break
			}
		}
	}
	return result
}

type testBackend struct {
	compactError error
}

func (testBackend) Backup(_ context.Context, destination string) error {
	return os.Mkdir(destination, 0o700)
}

func (testBackend) VerifyBackup(context.Context, string) (admin.BackupInfo, error) {
	return admin.BackupInfo{Sequence: 123, LiveKeys: 10}, nil
}

func (b testBackend) Compact(context.Context) (admin.CompactionResult, error) {
	if b.compactError != nil {
		return admin.CompactionResult{}, b.compactError
	}
	return admin.CompactionResult{UnlinkedBytes: 128, PinnedRetiredDataBytes: 256}, nil
}

func (testBackend) CreateIndex(context.Context, document.IndexDefinition) error { return nil }

func (testBackend) RebuildIndex(context.Context, string, string) error { return nil }

func (testBackend) DropIndex(_ context.Context, _, name string) error {
	if name == "missing" {
		return admin.ErrIndexNotFound
	}
	return nil
}

func testManager(t *testing.T, backend admin.Backend) *admin.Manager {
	t.Helper()
	manager, err := admin.Open(t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
	})
	return manager
}

func testClient(t *testing.T, manager *admin.Manager, storage storageView, actor string, options ...connect.ClientOption) adminv1connect.AdminServiceClient {
	t.Helper()
	mux := http.NewServeMux()
	path, handler := NewHandler(manager, storage, func(context.Context) string { return actor })
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return adminv1connect.NewAdminServiceClient(server.Client(), server.URL, options...)
}
