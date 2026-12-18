package projects

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/pkg/types"
)

// Live event types, published through [projectevents] and delivered to
// sockets as `project.event` frames.
const (
	EventProjectCreated    = "project.created"
	EventProjectUpdated    = "project.updated"
	EventProjectDeleted    = "project.deleted"
	EventProjectArchived   = "project.archived"
	EventProjectUnarchived = "project.unarchived"
	EventMemberAdded       = "member.added"
	EventMemberRemoved     = "member.removed"
	EventMemberUpdated     = "member.updated"
	EventTaskCreated       = "task.created"
	EventTaskUpdated       = "task.updated"
	EventTaskDeleted       = "task.deleted"
	EventStatusCreated     = "status.created"
	EventStatusUpdated     = "status.updated"
	EventStatusDeleted     = "status.deleted"
	EventBoardCreated      = "board.created"
	EventBoardUpdated      = "board.updated"
	EventBoardDeleted      = "board.deleted"
	EventMilestoneCreated  = "milestone.created"
	EventMilestoneUpdated  = "milestone.updated"
	EventMilestoneDeleted  = "milestone.deleted"
	EventLabelsChanged     = "labels.changed"
	EventSprintClosed      = "sprint.closed"
)

// Live event types of project groups, published through [projectevents]
// and delivered to sockets as `project_group.event` frames.
const (
	EventGroupCreated        = "project_group.created"
	EventGroupUpdated        = "project_group.updated"
	EventGroupDeleted        = "project_group.deleted"
	EventGroupMembersChanged = "project_group.members.changed"
	// EventStatusesChanged tells a group's statuses changed, and a
	// project its set of statuses did (a copy, a change of set, an
	// inheritance switch).
	EventStatusesChanged = "statuses.changed"
)

// PublishLive publishes a live event of a project that another package
// changed (a task's comments), in the transaction of the change, to the
// project's audience. `data` is encoded as JSON.
func (i *Instance) PublishLive(ctx context.Context, tx pgx.Tx, project types.IDV7, eventType string, data any) error {
	return i.live.Publish(ctx, tx, projectevents.Event{Project: project, Type: eventType, Data: data})
}

// publishGroupEvent publishes a live event of a project group in the
// transaction of the change.
func (i *Instance) publishGroupEvent(
	ctx context.Context,
	tx pgx.Tx,
	group types.IDV7,
	eventType string,
	data eventData,
) error {
	return i.live.PublishGroup(ctx, tx, projectevents.GroupEvent{Group: group, Type: eventType, Data: data})
}

// eventData identifies what changed.
type eventData struct {
	ID         *types.IDV7 `json:"id,omitempty"`
	ParentTask *types.IDV7 `json:"parent_task,omitempty"`
	User       *types.IDV7 `json:"user,omitempty"`
	Sprint     *int32      `json:"sprint,omitempty"`
}

// publishEvent publishes a live event of a project in the transaction of
// the change. `only` restricts it to some users (an unshared board's
// owner); otherwise the project's audience gets it.
func (i *Instance) publishEvent(
	ctx context.Context,
	tx pgx.Tx,
	project types.IDV7,
	eventType string,
	data eventData,
	only ...types.IDV7,
) error {
	return i.live.Publish(ctx, tx, projectevents.Event{Project: project, Type: eventType, Data: data, Only: only})
}

// publishFreshEvent is [Instance.publishEvent] that also reaches `extra`
// users outside a private project's audience (a removed member).
func (i *Instance) publishFreshEvent(
	ctx context.Context,
	tx pgx.Tx,
	project types.IDV7,
	eventType string,
	data eventData,
	extra ...types.IDV7,
) error {
	return i.live.Publish(ctx, tx, projectevents.Event{Project: project, Type: eventType, Data: data, Also: extra})
}
