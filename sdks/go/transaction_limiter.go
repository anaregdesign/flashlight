package sdk

import (
	"context"
	"errors"
	"time"
)

// TransactionLimiter bounds concurrent transactions in a caller-selected group.
// Multiple goroutines can use the same limiter for a group of contended keys.
type TransactionLimiter struct {
	client *Namespace
	slots  chan struct{}
}

// NewTransactionLimiter creates a limiter for one Namespace and one caller-selected
// group. Create separate limiters for unrelated groups so they can run independently.
// A limiter only coordinates calls made through that instance in this process.
func NewTransactionLimiter(client *Namespace, maxConcurrent int) (*TransactionLimiter, error) {
	if client == nil || maxConcurrent < 1 {
		return nil, invalidTransaction(errors.New("transaction limiter requires a client and a positive concurrency limit"))
	}
	return &TransactionLimiter{client: client, slots: make(chan struct{}, maxConcurrent)}, nil
}

// RunTransaction waits for a slot under ctx before executing Namespace.RunTransaction.
// The slot covers the entire transaction, including retries. The callback must
// keep the supplied context and must not wait for another transaction through
// this limiter.
func (l *TransactionLimiter) RunTransaction(
	ctx context.Context,
	keys []Key,
	write func(context.Context, []BatchGetResult) ([]Operation, error),
) (*time.Time, error) {
	if l == nil || l.client == nil {
		return nil, invalidTransaction(errors.New("transaction limiter is not initialized"))
	}
	parent, _ := ctx.Value(transactionSlotContextKey{}).(*transactionSlot)
	for held := parent; held != nil; held = held.parent {
		if held.slots == l.slots {
			return nil, invalidTransaction(errors.New("transaction callback already holds a slot in this limiter"))
		}
	}
	select {
	case l.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-l.slots }()
	ctx = context.WithValue(ctx, transactionSlotContextKey{}, &transactionSlot{slots: l.slots, parent: parent})
	return l.client.RunTransaction(ctx, keys, write)
}

type transactionSlotContextKey struct{}

type transactionSlot struct {
	slots  chan struct{}
	parent *transactionSlot
}
