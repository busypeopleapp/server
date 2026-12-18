package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// RunExclusive runs `fn` on at most one server instance at a time.
//
// It begins a transaction on the write connection and takes the
// transaction-level advisory lock derived from `name`
// (`pg_try_advisory_xact_lock(hashtextextended(name, 0))`). When another
// instance holds it, `fn` is skipped and RunExclusive returns false with no
// error. Otherwise `fn` runs in that transaction, which is committed when
// `fn` succeeds and rolled back when it fails; the lock is released either
// way.
//
// Guarded jobs must still be idempotent: the lock prevents concurrent runs,
// not repeated ones.
func RunExclusive(
	ctx context.Context,
	h Handler,
	name string,
	fn func(ctx context.Context, tx pgx.Tx) error,
) (bool, error) {
	tx, err := h.Write().GetConn().Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to begin transaction for %s: %w", name, err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var locked bool
	if err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))", name).
		Scan(&locked); err != nil {
		return false, fmt.Errorf("failed to take the %s lock: %w", name, err)
	}
	if !locked {
		return false, nil
	}

	if err = fn(ctx, tx); err != nil {
		return true, err
	}
	if err = tx.Commit(ctx); err != nil {
		return true, fmt.Errorf("failed to commit %s: %w", name, err)
	}
	tx = nil
	return true, nil
}
