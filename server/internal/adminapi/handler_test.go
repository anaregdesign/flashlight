package adminapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/admin/v1/adminv1connect"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/document"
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

func TestStatusAndIndexPaging(t *testing.T) {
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
	client := testClient(t, nil, storage, "")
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

func TestMutationRequiresTrustedActor(t *testing.T) {
	client := testClient(t, nil, testStorage{}, "")
	req := connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-1"})
	req.Header().Set("X-Flashlight-Actor", "spiffe://flashlight/operator")
	if _, err := client.StartBackup(t.Context(), req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("expected permission denied, got %v", err)
	}
}

func TestBackupOperationCarriesActorAndVerifiedMetadata(t *testing.T) {
	manager, err := admin.Open(t.TempDir(), testBackend{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
	})
	const actor = "spiffe://flashlight/operator"
	client := testClient(t, manager, testStorage{}, actor)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started, err := client.StartBackup(ctx, connect.NewRequest(&adminv1.StartBackupRequest{RequestId: "backup-1"}))
	if err != nil {
		t.Fatal(err)
	}
	operation := started.Msg.GetOperation()
	if operation.GetActor() != actor || operation.GetId() == "" || operation.GetBackupId() == "" ||
		operation.GetState() != adminv1.OperationState_OPERATION_STATE_RUNNING || operation.GetFinishedAt() != nil {
		t.Fatalf("unexpected accepted operation: %v", operation)
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for operation.GetState() == adminv1.OperationState_OPERATION_STATE_RUNNING {
		select {
		case <-ticker.C:
			updated, err := client.GetOperation(ctx, connect.NewRequest(&adminv1.GetOperationRequest{OperationId: operation.GetId()}))
			if err != nil {
				t.Fatal(err)
			}
			operation = updated.Msg.GetOperation()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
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

type testBackend struct{}

func (testBackend) Backup(_ context.Context, destination string) error {
	return os.Mkdir(destination, 0o700)
}

func (testBackend) VerifyBackup(context.Context, string) (admin.BackupInfo, error) {
	return admin.BackupInfo{Sequence: 123, LiveKeys: 10}, nil
}

func (testBackend) Compact(context.Context) (admin.CompactionResult, error) {
	return admin.CompactionResult{}, nil
}

func testClient(t *testing.T, manager *admin.Manager, storage storageView, actor string) adminv1connect.AdminServiceClient {
	t.Helper()
	mux := http.NewServeMux()
	path, handler := NewHandler(manager, storage, func(context.Context) string { return actor })
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return adminv1connect.NewAdminServiceClient(server.Client(), server.URL)
}
