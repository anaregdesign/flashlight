package hitchstore

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/server/internal/document"
	hitch "github.com/anaregdesign/hitch/sdk"
)

// These ranks implement the commutative verdict join in Operations.lean.
// Return one dominant error after joining the tasks. errors.Is on a bag
// of unrelated failures would let a transient error mask corruption.
type verdict uint8

const (
	success verdict = iota
	retry
	cancelled
	terminal
	uncertain
)

func classify(err error) verdict {
	switch {
	case err == nil:
		return success
	case errors.Is(err, document.ErrUnknownCommit), errors.Is(err, hitch.ErrUnknownCommit):
		return uncertain
	case errors.Is(err, context.Canceled):
		return cancelled
	case errors.Is(err, document.ErrConflict), errors.Is(err, document.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		return retry
	default:
		return terminal
	}
}

// Preserve the cause for diagnosis. Only recognized transient SDK errors
// can reopen a stream. Local request limits and invalid data are terminal.
func projectionError(err error) error {
	switch {
	case errors.Is(err, hitch.ErrUnknownCommit):
		return errors.Join(document.ErrUnknownCommit, err)
	case errors.Is(err, hitch.ErrPermissionDenied), errors.Is(err, hitch.ErrUnauthenticated), errors.Is(err, hitch.ErrInvalidArgument), errors.Is(err, hitch.ErrOffsetExpired):
		return err
	case errors.Is(err, hitch.ErrTransactionConflict):
		return errors.Join(document.ErrConflict, err)
	case errors.Is(err, hitch.ErrUnavailable), errors.Is(err, hitch.ErrResourceExhausted):
		return errors.Join(document.ErrUnavailable, err)
	}
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeResourceExhausted, connect.CodeDeadlineExceeded:
		return errors.Join(document.ErrUnavailable, err)
	}
	return err
}

func projectionDeliveryError(err error) error {
	switch {
	case errors.Is(err, hitch.ErrUnknownCommit):
		return projectionError(err)
	case errors.Is(err, hitch.ErrOffsetExpired):
		return document.ErrOffsetExpired
	case errors.Is(err, hitch.ErrPermissionDenied), errors.Is(err, hitch.ErrUnauthenticated):
		return document.ErrChangeFeedNotReady
	case connect.CodeOf(err) == connect.CodeAborted:
		return document.ErrConflict
	}
	return projectionError(err)
}

func jitter(base time.Duration) time.Duration {
	return base/2 + rand.N(base-base/2)
}
