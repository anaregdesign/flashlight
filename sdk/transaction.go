package sdk

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"connectrpc.com/connect"
	flashlightv1 "github.com/anaregdesign/flashlight/pb/flashlight/v1"
	"google.golang.org/protobuf/proto"
)

const (
	maxTransactionKeys     = 32
	maxTransactionAttempts = 5
)

// RunTransaction reads 1 to 32 distinct keys in one snapshot and calls write
// with the results in key order. write may return up to one Put or Delete per
// declared key. The commit guards every read key, including keys without writes.
// If write returns no operations, the snapshot read completes the transaction.
//
// On a definite concurrent change, RunTransaction can call write again with a
// fresh snapshot. The callback must tolerate repeated calls and should avoid
// external side effects. Only a successful commit returns the new Put update
// times, in callback operation order.
func (c *Client) RunTransaction(
	ctx context.Context,
	keys []Key,
	write func(context.Context, []BatchGetResult) ([]Operation, error),
) ([]time.Time, error) {
	if len(keys) == 0 || len(keys) > maxTransactionKeys {
		return nil, invalidTransaction(fmt.Errorf("transaction requires 1 to %d keys", maxTransactionKeys))
	}
	if write == nil {
		return nil, invalidTransaction(errors.New("transaction callback is missing"))
	}
	keys = slices.Clone(keys)
	declared := make(map[Key]struct{}, len(keys))
	for _, key := range keys {
		if _, duplicate := declared[key]; duplicate {
			return nil, invalidTransaction(fmt.Errorf("transaction repeats key %q/%q", key.Collection, key.ID))
		}
		declared[key] = struct{}{}
	}

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		snapshot, err := c.BatchGet(ctx, keys)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		guards := make(map[Key]*Precondition, len(keys))
		for _, result := range snapshot {
			if result.Document == nil {
				guards[result.Key] = Exists(false)
			} else {
				guards[result.Key] = UpdatedAt(result.Document.UpdateTime)
			}
		}

		writes, err := write(ctx, snapshot)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(writes) == 0 {
			return nil, nil
		}
		operations, err := guardedOperations(keys, guards, writes)
		if err != nil {
			return nil, invalidTransaction(err)
		}
		updated, err := c.Apply(ctx, operations...)
		if err == nil || attempt == maxTransactionAttempts || !retryTransaction(err) {
			return updated, err
		}
		if err := waitTransactionRetry(ctx, attempt); err != nil {
			return nil, err
		}
	}
}

func invalidTransaction(err error) error {
	return connect.NewError(connect.CodeInvalidArgument, err)
}

func guardedOperations(keys []Key, guards map[Key]*Precondition, writes []Operation) ([]Operation, error) {
	operations := make([]Operation, 0, len(keys))
	for i, op := range writes {
		wire := op.message
		if wire.GetKey() == nil {
			return nil, fmt.Errorf("transaction operation %d has no key", i)
		}
		key := fromProtoKey(wire.GetKey())
		guard, ok := guards[key]
		if !ok {
			return nil, fmt.Errorf("transaction operation %d targets an undeclared or repeated key %q/%q", i, key.Collection, key.ID)
		}
		delete(guards, key)

		var condition *flashlightv1.Precondition
		var guarded Operation
		switch change := wire.GetChange().(type) {
		case *flashlightv1.Operation_Put:
			condition = change.Put.GetCurrentDocument()
			guarded = PutOperation(key, Put{message: &flashlightv1.Put{
				Body:            change.Put.GetBody(),
				UpdateMask:      change.Put.GetUpdateMask(),
				CurrentDocument: guard.toProto(),
			}})
		case *flashlightv1.Operation_Delete:
			condition = change.Delete.GetCurrentDocument()
			guarded = DeleteOperation(key, guard)
		default:
			return nil, fmt.Errorf("transaction operation %d must be a Put or Delete", i)
		}
		if err := checkTransactionPrecondition(condition, guard.toProto()); err != nil {
			return nil, fmt.Errorf("transaction operation %d: %w", i, err)
		}
		operations = append(operations, guarded)
	}
	for _, key := range keys {
		if guard := guards[key]; guard != nil {
			operations = append(operations, CheckOperation(key, guard))
		}
	}
	return operations, nil
}

func checkTransactionPrecondition(given, guard *flashlightv1.Precondition) error {
	if given == nil {
		return nil
	}
	if err := validatePrecondition(given); err != nil {
		return err
	}
	updated := guard.GetUpdateTime()
	switch condition := given.GetConditionType().(type) {
	case *flashlightv1.Precondition_Exists:
		if condition.Exists == (updated != nil) {
			return nil
		}
	case *flashlightv1.Precondition_UpdateTime:
		if proto.Equal(condition.UpdateTime, updated) {
			return nil
		}
	}
	return errors.New("precondition does not match the transaction snapshot")
}

func retryTransaction(err error) bool {
	if !connect.IsWireError(err) {
		return false
	}
	var status *connect.Error
	if !errors.As(err, &status) {
		return false
	}
	switch status.Code() {
	case connect.CodeAborted, connect.CodeNotFound, connect.CodeAlreadyExists:
		unknown := string((&flashlightv1.CommitOutcomeUnknown{}).ProtoReflect().Descriptor().FullName())
		for _, detail := range status.Details() {
			if detail.Type() == unknown {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func waitTransactionRetry(ctx context.Context, attempt int) error {
	delay := 2 * time.Millisecond << (attempt - 1)
	timer := time.NewTimer(delay/2 + time.Duration(rand.Int64N(int64(delay))))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
