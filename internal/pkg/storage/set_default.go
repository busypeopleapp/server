package storage

import (
	"context"
	"fmt"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// SetDefault promotes the given storage to be the instance default. The
// previously-default storage (if any) is demoted to a non-default state in
// the same transaction — the partial unique index on `is_default` rejects
// any write that would leave two defaults at once, so the demote-then-promote
// order is required. Workspaces waiting for a storage, created while there
// was no default, get it.
//
// Returns ErrNoSuchStorage when the requested id does not match a row.
func (i *Instance) SetDefault(ctx context.Context, id types.IDV7) error {
	tx, err := i.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			i.logger.Warn("failed to rollback set-default transaction", zap.Error(rollbackErr))
		}
	}()

	queries := i.db.Write().GetRepository().WithTx(tx)

	if clearErr := queries.ClearDefaultStorage(ctx); clearErr != nil {
		i.logger.Warn("failed to clear default storage", zap.Error(clearErr))
		return db.Error(clearErr)
	}

	rows, setErr := queries.SetDefaultStorage(ctx, id)
	if setErr != nil {
		i.logger.Warn("failed to set default storage", zap.Error(setErr))
		return db.Error(setErr)
	}
	if rows == 0 {
		return ErrNoSuchStorage
	}

	forget, assignErr := i.workspaces.AssignDefaultStorage(ctx, tx)
	if assignErr != nil {
		return fmt.Errorf("failed to assign the default storage to workspaces: %w", assignErr)
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return fmt.Errorf("failed to commit set-default transaction: %w", commitErr)
	}
	committed = true
	forget(ctx)
	return i.refreshList(ctx)
}
