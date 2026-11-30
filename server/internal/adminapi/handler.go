package adminapi

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	"github.com/anaregdesign/flashlight/pb/flashlight/admin/v1/adminv1connect"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"github.com/anaregdesign/flashlight/server/internal/connectapi"
	"github.com/anaregdesign/flashlight/server/internal/document"
)

const maxPageSize = 100

type storageView interface {
	AdminStatus() admin.StorageStatus
	AdminListIndexes(collection, afterCollection, afterName string, limit int) []document.IndexDefinition
}

type handler struct {
	manager *admin.Manager
	storage storageView
	actor   func(context.Context) string
}

func NewHandler(manager *admin.Manager, storage storageView, actor func(context.Context) string, interceptors ...connect.Interceptor) (string, http.Handler) {
	return adminv1connect.NewAdminServiceHandler(
		&handler{manager: manager, storage: storage, actor: actor},
		connect.WithReadMaxBytes(connectapi.MaxMessageBytes),
		connect.WithSendMaxBytes(connectapi.MaxMessageBytes),
		connect.WithInterceptors(interceptors...),
	)
}

// IsReadProcedure is an allowlist for administrators with read-only access.
func IsReadProcedure(path string) bool {
	switch path {
	case adminv1connect.AdminServiceGetServerStatusProcedure,
		adminv1connect.AdminServiceListIndexesProcedure,
		adminv1connect.AdminServiceListBackupsProcedure,
		adminv1connect.AdminServiceGetOperationProcedure,
		adminv1connect.AdminServiceListOperationsProcedure:
		return true
	default:
		return false
	}
}

func (h *handler) GetServerStatus(context.Context, *connect.Request[adminv1.GetServerStatusRequest]) (*connect.Response[adminv1.GetServerStatusResponse], error) {
	status := h.storage.AdminStatus()
	return connect.NewResponse(&adminv1.GetServerStatusResponse{
		Fenced:                   status.Fenced,
		SelectedDataBytes:        status.SelectedDataBytes,
		AvailableBytes:           status.AvailableBytes,
		WriteReserveBytes:        status.WriteReserveBytes,
		PendingReclaimDataBytes:  status.PendingReclaimDataBytes,
		PinnedRetiredDataBytes:   status.PinnedRetiredDataBytes,
		CompactionDeferredReason: status.CompactionDeferredReason,
		CompactionFailed:         status.CompactionFailed,
	}), nil
}

func (h *handler) StartBackup(ctx context.Context, req *connect.Request[adminv1.StartBackupRequest]) (*connect.Response[adminv1.StartBackupResponse], error) {
	operation, err := h.start(ctx, admin.KindBackup, req.Msg.GetRequestId(), "")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.StartBackupResponse{Operation: operation}), nil
}

func (h *handler) StartBackupVerification(ctx context.Context, req *connect.Request[adminv1.StartBackupVerificationRequest]) (*connect.Response[adminv1.StartBackupVerificationResponse], error) {
	operation, err := h.start(ctx, admin.KindVerifyBackup, req.Msg.GetRequestId(), req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.StartBackupVerificationResponse{Operation: operation}), nil
}

func (h *handler) StartCompaction(ctx context.Context, req *connect.Request[adminv1.StartCompactionRequest]) (*connect.Response[adminv1.StartCompactionResponse], error) {
	operation, err := h.start(ctx, admin.KindCompaction, req.Msg.GetRequestId(), "")
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.StartCompactionResponse{Operation: operation}), nil
}

func (h *handler) start(ctx context.Context, kind admin.Kind, requestID, backupID string) (*adminv1.Operation, error) {
	actor, err := h.operator(ctx)
	if err != nil {
		return nil, err
	}
	operation, err := h.manager.Start(ctx, kind, requestID, backupID, actor)
	if err != nil {
		return nil, rpcError(err)
	}
	return toOperation(operation), nil
}

func (h *handler) operator(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", rpcError(err)
	}
	actor := h.actor(ctx)
	if actor == "" {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("operator identity required"))
	}
	return actor, nil
}

func (h *handler) GetOperation(ctx context.Context, req *connect.Request[adminv1.GetOperationRequest]) (*connect.Response[adminv1.GetOperationResponse], error) {
	operation, err := h.manager.Get(ctx, req.Msg.GetOperationId())
	if err != nil {
		return nil, rpcError(err)
	}
	return connect.NewResponse(&adminv1.GetOperationResponse{Operation: toOperation(operation)}), nil
}

func (h *handler) ListOperations(ctx context.Context, req *connect.Request[adminv1.ListOperationsRequest]) (*connect.Response[adminv1.ListOperationsResponse], error) {
	if req.Msg.GetPageSize() > maxPageSize {
		return nil, rpcError(admin.ErrInvalidArgument)
	}
	operations, next, err := h.manager.List(ctx, req.Msg.GetPageToken(), int(req.Msg.GetPageSize()))
	if err != nil {
		return nil, rpcError(err)
	}
	result := make([]*adminv1.Operation, len(operations))
	for i, operation := range operations {
		result[i] = toOperation(operation)
	}
	return connect.NewResponse(&adminv1.ListOperationsResponse{Operations: result, NextPageToken: next}), nil
}

func (h *handler) ListBackups(ctx context.Context, req *connect.Request[adminv1.ListBackupsRequest]) (*connect.Response[adminv1.ListBackupsResponse], error) {
	if req.Msg.GetPageSize() > maxPageSize {
		return nil, rpcError(admin.ErrInvalidArgument)
	}
	backups, next, err := h.manager.ListBackups(ctx, req.Msg.GetPageToken(), int(req.Msg.GetPageSize()))
	if err != nil {
		return nil, rpcError(err)
	}
	result := make([]*adminv1.Backup, len(backups))
	for i, backup := range backups {
		result[i] = toBackup(backup)
	}
	return connect.NewResponse(&adminv1.ListBackupsResponse{Backups: result, NextPageToken: next}), nil
}

func rpcError(err error) *connect.Error {
	switch {
	case errors.Is(err, admin.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, admin.ErrInvalidArgument)
	case errors.Is(err, document.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, document.ErrResourceLimit):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, admin.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, admin.ErrNotFound)
	case errors.Is(err, admin.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, admin.ErrConflict)
	case errors.Is(err, admin.ErrBusy):
		return connect.NewError(connect.CodeResourceExhausted, admin.ErrBusy)
	case errors.Is(err, admin.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, admin.ErrUnavailable)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	default:
		return connect.NewError(connect.CodeInternal, errors.New("internal maintenance error"))
	}
}
