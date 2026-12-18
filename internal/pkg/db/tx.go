package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

// EnsureTx returns an owned transaction if no external tx is provided.
//
// Pattern: callers expose a variadic `tx ...pgx.Tx` parameter so they can be
// composed inside a larger transaction. If the caller passes one, it is
// reused (the caller owns commit). If not, EnsureTx begins a new transaction
// and returns it as the first return value (non-nil only in that case) —
// callers are expected to commit it via [CommitIfOwned] and roll it back
// via [RollbackIfNeeded] in a deferred call.
//
// The returned slice always contains exactly one tx, suitable for passing
// through to nested calls.
func EnsureTx(ctx context.Context, h Handler, tx []pgx.Tx) (pgx.Tx, []pgx.Tx, error) {
	if len(tx) > 0 {
		return nil, tx, nil
	}
	ownTx, err := h.Write().GetConn().Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	return ownTx, []pgx.Tx{ownTx}, nil
}

// CommitIfOwned commits the transaction if it was created by [EnsureTx]
// (i.e. ownTx is non-nil). On success, sets *ownTx to nil so a deferred
// [RollbackIfNeeded] becomes a no-op.
func CommitIfOwned(ctx context.Context, ownTx *pgx.Tx) error {
	if *ownTx == nil {
		return nil
	}
	if err := (*ownTx).Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	*ownTx = nil
	return nil
}

// RollbackIfNeeded rolls back the transaction if it is still open (non-nil).
// Intended for use with `defer` paired with [EnsureTx] / [CommitIfOwned].
// A rollback failure is logged with the provided logger but not returned —
// the original error from the caller's flow is what should propagate.
func RollbackIfNeeded(ctx context.Context, ownTx *pgx.Tx, logger *zap.Logger) {
	if *ownTx == nil {
		return
	}
	if err := (*ownTx).Rollback(ctx); err != nil {
		logger.Warn("failed to rollback transaction", zap.Error(err))
	}
}
