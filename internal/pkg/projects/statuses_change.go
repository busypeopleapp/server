package projects

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// What happens to a project's statuses (StatusesChange.Kind).
const (
	// StatusesCopied is a copy: the project keeps its group's statuses
	// and their logic as its own; no task changes status.
	StatusesCopied = "copied"
	// StatusesReplaced is a change of set: the project's statuses go,
	// its tasks in one of them back to todo, and it uses its group's.
	StatusesReplaced = "replaced"
)

// StatusesChange is what a move, an inheritance switch or a group's
// deletion does to a project's statuses: a copy ([StatusesCopied]) or a
// change of set ([StatusesReplaced]). Removed, TasksReset and BoardsReset
// are only set for a change of set.
type StatusesChange struct {
	Kind string
	// Removed are the names of the statuses the project no longer has,
	// in their order.
	Removed []string
	// TasksReset is how many tasks go back to todo: those in one of the
	// removed statuses, neither done nor archived (done and archived ones
	// keep their state).
	TasksReset int64
	// BoardsReset are the boards whose columns named removed statuses:
	// they show every status of the new set.
	BoardsReset []BoardRef
}

// BoardRef names a board.
type BoardRef struct {
	ID   types.IDV7
	Name string
}

// statusesChangeDetails is the `statuses` part of an activity's details.
type statusesChangeDetails struct {
	Kind        string   `json:"kind"`
	Removed     []string `json:"removed,omitempty"`
	TasksReset  *int64   `json:"tasks_reset,omitempty"`
	BoardsReset *int     `json:"boards_reset,omitempty"`
}

// details is the `statuses` part of an activity's details; nil when the
// statuses are left alone.
func (c *StatusesChange) details() *statusesChangeDetails {
	if c == nil {
		return nil
	}
	out := &statusesChangeDetails{Kind: c.Kind}
	if c.Kind == StatusesReplaced {
		out.Removed = c.Removed
		if out.Removed == nil {
			out.Removed = []string{}
		}
		out.TasksReset = new(c.TasksReset)
		out.BoardsReset = new(len(c.BoardsReset))
	}
	return out
}

// planStatusesReplace previews a change of set of the project's
// statuses: the statuses it has now go.
func (i *Instance) planStatusesReplace(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
) (*StatusesChange, error) {
	statuses, err := q.SelectTaskStatuses(ctx, project)
	if err != nil {
		i.logger.Warn("failed to list the statuses a change of set removes", zap.Error(err))
		return nil, db.Error(err)
	}
	change := &StatusesChange{Kind: StatusesReplaced, Removed: make([]string, len(statuses))}
	for k, s := range statuses {
		change.Removed[k] = s.Name
	}
	if change.TasksReset, err = q.CountProjectTasksToReset(ctx, project); err != nil {
		i.logger.Warn("failed to count the tasks a change of set resets", zap.Error(err))
		return nil, db.Error(err)
	}
	boards, err := q.CountProjectBoardsWithStatuses(ctx, project)
	if err != nil {
		i.logger.Warn("failed to list the boards a change of set resets", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, b := range boards {
		change.BoardsReset = append(change.BoardsReset, BoardRef{ID: b.ID, Name: b.Name})
	}
	return change, nil
}

// replaceStatuses applies a change of set: every task of the project in
// a status goes back to todo, its boards naming statuses show them all,
// and its own statuses are deleted. Whether it then uses its group's
// statuses is set by the caller.
func (i *Instance) replaceStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project types.IDV7,
) error {
	tasks, err := q.ResetProjectTaskStatuses(ctx, project)
	if err != nil {
		i.logger.Warn("failed to send a project's tasks back to todo", zap.Error(err))
		return db.Error(err)
	}
	if _, err = q.ResetProjectBoardStatuses(ctx, project); err != nil {
		i.logger.Warn("failed to reset the statuses of a project's boards", zap.Error(err))
		return db.Error(err)
	}
	if _, err = q.DeleteProjectTaskStatuses(ctx, project); err != nil {
		i.logger.Warn("failed to delete a project's statuses", zap.Error(err))
		return db.Error(err)
	}
	return i.announceStatusesChange(ctx, tx, project, tasks)
}

// copyStatuses gives the project a copy of its group's statuses and
// their logic: its tasks and its boards move to the copies, keeping
// their places. Whether it then stops using its group's statuses is set
// by the caller.
func (i *Instance) copyStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project, group types.IDV7,
) error {
	statuses, err := q.SelectGroupTaskStatuses(ctx, group)
	if err != nil {
		i.logger.Warn("failed to list the statuses to copy", zap.Error(err))
		return db.Error(err)
	}
	oldIDs := make([]types.IDV7, len(statuses))
	newIDs := make([]types.IDV7, len(statuses))
	copies := make(map[types.IDV7]types.IDV7, len(statuses))
	// One by one, in their order: the copies keep it.
	for k, s := range statuses {
		row, insertErr := q.InsertTaskStatus(ctx, &repository.InsertTaskStatusParams{
			Project:       types.NewNullIDV7FromIDV7(&project),
			Name:          s.Name,
			FromTodo:      s.FromTodo,
			Color:         s.Color,
			AfterStatuses: []types.IDV7{},
			VisualEditorX: s.VisualEditorX,
			VisualEditorY: s.VisualEditorY,
			Completes:     s.Completes,
		})
		if insertErr != nil {
			i.logger.Warn("failed to copy a group status", zap.Error(insertErr))
			return db.Error(insertErr)
		}
		oldIDs[k], newIDs[k] = s.ID, row.ID
		copies[s.ID] = row.ID
	}
	for k, s := range statuses {
		if len(s.AfterStatuses) == 0 {
			continue
		}
		after := make([]types.IDV7, 0, len(s.AfterStatuses))
		for _, id := range s.AfterStatuses {
			if c, ok := copies[id]; ok {
				after = append(after, c)
			}
		}
		if err = q.SetTaskStatusAfterStatuses(ctx, &repository.SetTaskStatusAfterStatusesParams{
			ID: newIDs[k], AfterStatuses: after,
		}); err != nil {
			i.logger.Warn("failed to link the copies of group statuses", zap.Error(err))
			return db.Error(err)
		}
	}
	tasks, err := q.RemapProjectTaskStatuses(ctx, &repository.RemapProjectTaskStatusesParams{
		Project: project, Old: oldIDs, New: newIDs,
	})
	if err != nil {
		i.logger.Warn("failed to move a project's tasks to the copied statuses", zap.Error(err))
		return db.Error(err)
	}
	if err = q.RemapProjectBoardStatuses(ctx, &repository.RemapProjectBoardStatusesParams{
		Project: project, Old: oldIDs, New: newIDs,
	}); err != nil {
		i.logger.Warn("failed to move a project's boards to the copied statuses", zap.Error(err))
		return db.Error(err)
	}
	return i.announceStatusesChange(ctx, tx, project, tasks)
}

// announceStatusesChange tells the project's audience its statuses
// changed, and the broker each task whose status did.
func (i *Instance) announceStatusesChange(
	ctx context.Context,
	tx pgx.Tx,
	project types.IDV7,
	tasks []types.IDV7,
) error {
	for _, task := range tasks {
		if _, err := i.broker.Publish(ctx, broker.ChannelNormal, messages.NewTaskUpdated(task, project),
			broker.WithTX(tx)); err != nil {
			return err
		}
	}
	return i.publishEvent(ctx, tx, project, EventStatusesChanged, eventData{})
}
