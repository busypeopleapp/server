package projects

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// GetTaskByNumber retrieves a task of `workspace` by its number (the
// "#123" shown to people). Returns [ErrNoSuchTask] when no task of the
// workspace has it. Visibility must be enforced by the caller, using the
// task's project.
func (i *Instance) GetTaskByNumber(
	ctx context.Context,
	workspace types.IDV7,
	number int64,
	tx ...pgx.Tx,
) (Task, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectTaskByNumber(ctx, &repository.SelectTaskByNumberParams{Workspace: workspace, Number: number})
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get task by number")
		return Task{}, db.Error(err)
	}
	return i.loadTaskLabels(
		ctx,
		taskWithCounts(&row.Task, row.SubTasksCount, row.SubTasksDoneCount, row.CommentsCount),
		tx...)
}

// ParseTaskNumber reads a task number as people write it: "123" or
// "#123", surrounding spaces ignored. Reports false for anything else.
func ParseTaskNumber(s string) (int64, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if s == "" || s[0] == '+' || s[0] == '-' {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// claimTaskNumber returns the workspace of `project` and the next task
// number of that workspace. ClaimTaskNumber locks the workspace row for
// the rest of the transaction, so concurrent creations get distinct
// numbers.
func (i *Instance) claimTaskNumber(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	tx ...pgx.Tx,
) (types.IDV7, int64, error) {
	p, err := i.Get(ctx, project, tx...)
	if err != nil {
		return types.IDV7{}, 0, err
	}
	number, err := q.ClaimTaskNumber(ctx, p.Workspace())
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to claim a task number")
		return types.IDV7{}, 0, db.Error(err)
	}
	return p.Workspace(), number, nil
}
