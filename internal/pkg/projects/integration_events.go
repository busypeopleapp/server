package projects

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// taskComment is the data of a task.commented change: the comment thread
// the comment opened.
type taskComment struct {
	Thread *types.IDV7 `json:"thread,omitempty"`
}

// integrationChange tells the workspace's integrations about a task's
// activity (see [integrationevents]): created, updated (the activity's
// detail naming what changed), commented or deleted. Other activities
// tell them nothing.
func (i *Instance) integrationChange(ctx context.Context, p RecordActivityParams, tx ...pgx.Tx) error {
	if p.Subject != repository.ProjectActivitySubjectTask && p.Subject != repository.ProjectActivitySubjectSubTask {
		return nil
	}
	c := integrationevents.Change{Actor: &p.User, Scope: &p.Project, Object: p.SubjectID}
	switch p.Action {
	case repository.ProjectActivityActionCreate:
		c.Type = integrationevents.TaskCreated
	case repository.ProjectActivityActionUpdate:
		c.Type = integrationevents.TaskUpdated
		if p.Details != nil {
			c.Changes = []string{*p.Details}
		}
	case repository.ProjectActivityActionArchive:
		c.Type, c.Changes = integrationevents.TaskUpdated, []string{integrationevents.ChangeArchived}
	case repository.ProjectActivityActionComplete:
		c.Type, c.Changes = integrationevents.TaskUpdated, []string{integrationevents.ChangeCompleted}
	case repository.ProjectActivityActionClose:
		c.Type, c.Changes = integrationevents.TaskUpdated, []string{integrationevents.ChangeClosed}
	case repository.ProjectActivityActionComment:
		c.Type, c.Data = integrationevents.TaskCommented, taskComment{Thread: p.Thread}
	case repository.ProjectActivityActionDelete:
		c.Type = integrationevents.TaskDeleted
	default:
		return nil
	}
	var t pgx.Tx
	if len(tx) > 0 {
		t = tx[0]
	}
	return i.integrations.Publish(ctx, t, c)
}
