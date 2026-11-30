package adminapi

import (
	"time"

	adminv1 "github.com/anaregdesign/flashlight/pb/flashlight/admin/v1"
	"github.com/anaregdesign/flashlight/server/internal/admin"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func toOperation(operation admin.Operation) *adminv1.Operation {
	result := &adminv1.Operation{
		Id:         operation.ID,
		RequestId:  operation.RequestID,
		Kind:       toKind(operation.Kind),
		State:      toState(operation.State),
		BackupId:   operation.BackupID,
		StartedAt:  timestamp(operation.StartedAt),
		FinishedAt: timestamp(operation.FinishedAt),
		ErrorCode:  operation.ErrorCode,
		Actor:      operation.Actor,
	}
	if operation.Index != nil {
		result.Index = toIndex(*operation.Index)
	}
	switch {
	case operation.Backup != nil:
		result.Result = &adminv1.Operation_Backup{Backup: toBackup(*operation.Backup)}
	case operation.Compaction != nil:
		result.Result = &adminv1.Operation_Compaction{Compaction: &adminv1.CompactionResult{
			UnlinkedBytes:          operation.Compaction.UnlinkedBytes,
			PinnedRetiredDataBytes: operation.Compaction.PinnedRetiredDataBytes,
		}}
	}
	return result
}

func toBackup(backup admin.Backup) *adminv1.Backup {
	return &adminv1.Backup{
		Id:                backup.ID,
		CreatedAt:         timestamp(backup.CreatedAt),
		VerifiedAt:        timestamp(backup.VerifiedAt),
		CommittedSequence: backup.Info.Sequence,
		LiveKeys:          backup.Info.LiveKeys,
	}
}

func toKind(kind admin.Kind) adminv1.OperationKind {
	switch kind {
	case admin.KindBackup:
		return adminv1.OperationKind_OPERATION_KIND_BACKUP
	case admin.KindVerifyBackup:
		return adminv1.OperationKind_OPERATION_KIND_VERIFY_BACKUP
	case admin.KindCompaction:
		return adminv1.OperationKind_OPERATION_KIND_COMPACTION
	case admin.KindCreateIndex:
		return adminv1.OperationKind_OPERATION_KIND_CREATE_INDEX
	case admin.KindRebuildIndex:
		return adminv1.OperationKind_OPERATION_KIND_REBUILD_INDEX
	case admin.KindDropIndex:
		return adminv1.OperationKind_OPERATION_KIND_DROP_INDEX
	default:
		return adminv1.OperationKind_OPERATION_KIND_UNSPECIFIED
	}
}

func toState(state admin.State) adminv1.OperationState {
	switch state {
	case admin.StateRunning:
		return adminv1.OperationState_OPERATION_STATE_RUNNING
	case admin.StateSucceeded:
		return adminv1.OperationState_OPERATION_STATE_SUCCEEDED
	case admin.StateFailed:
		return adminv1.OperationState_OPERATION_STATE_FAILED
	case admin.StateInterrupted:
		return adminv1.OperationState_OPERATION_STATE_INTERRUPTED
	default:
		return adminv1.OperationState_OPERATION_STATE_UNSPECIFIED
	}
}

func timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
