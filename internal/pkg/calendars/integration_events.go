package calendars

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// integrationChange tells the workspace's integrations about an event
// created or changed (see [integrationevents]); invitations go through
// [Instance.notifyInvited]. Other live events tell them nothing.
func (i *Instance) integrationChange(
	ctx context.Context,
	tx pgx.Tx,
	workspace, calendar types.IDV7,
	eventType string,
	event *types.IDV7,
) error {
	if event == nil {
		return nil
	}
	c := integrationevents.Change{Workspace: workspace, Scope: &calendar, Object: *event}
	switch eventType {
	case EventEventCreated:
		c.Type = integrationevents.EventCreated
	case EventEventUpdated:
		c.Type = integrationevents.EventUpdated
	default:
		return nil
	}
	return i.integrations.Publish(ctx, tx, c)
}
