// Package projectevents publishes the live events of projects, their
// boards and tasks on the projects channel, routed by workspace, for the
// realtime package to deliver to the sockets allowed to see them. See
// README.md.
package projectevents

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module of the live project events.
var Module = fx.Module("projectevents",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*broker.Instance)),
	)),
)

// Event is a live change of a project.
type Event struct {
	Project types.IDV7
	// Type is the kind of change, e.g. `task.updated`.
	Type string
	// Data identifies what changed; encoded as JSON.
	Data any
	// Only restricts the event to these users (an unshared board's owner).
	// Empty: the project's audience.
	Only []types.IDV7
	// Also adds users outside the audience (a member just removed from a
	// private project).
	Also []types.IDV7
}

// Instance publishes live project events.
type Instance struct {
	broker Broker
	db     db.Handler
	logger *zap.Logger
}

// New creates the live project events publisher. Bridged (fx.From) params
// come first so the annotation maps them positionally.
func New(b Broker, handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{broker: b, db: handler, logger: log.ComponentLogger(logger, "projectevents")}
}

// Publish publishes a live event in the transaction of the change, so it
// goes out once that commits. A public project's events go to the whole
// workspace; a private project's to its members and the workspace admins,
// read in the transaction (its privacy or members may have just changed).
func (i *Instance) Publish(ctx context.Context, tx pgx.Tx, e Event) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	scope, err := q.SelectProjectLiveScope(ctx, e.Project)
	if err != nil {
		i.logger.Warn("failed to read the project of a live event", zap.Error(err))
		return db.Error(err)
	}
	recipients := e.Only
	if len(recipients) == 0 && scope.Private {
		if recipients, err = q.SelectPrivateProjectAudience(ctx, &repository.SelectPrivateProjectAudienceParams{
			Project: e.Project, Workspace: scope.Workspace,
		}); err != nil {
			i.logger.Warn("failed to read a private project's audience", zap.Error(err))
			return db.Error(err)
		}
		recipients = append(recipients, e.Also...)
		if len(recipients) == 0 {
			return nil
		}
	}
	payload, err := json.Marshal(e.Data)
	if err != nil {
		return fmt.Errorf("failed to encode live event: %w", err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelProjects,
		messages.NewProjectEvent(scope.Workspace, e.Project, e.Type, payload, recipients),
		broker.WithTX(tx),
		broker.WithRoutingKey(scope.Workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish live event: %w", err)
	}
	EventsPublishedTotal.Inc(e.Type)
	return nil
}

// GroupEvent is a live change of a project group: the group itself, its
// members or its own label categories.
type GroupEvent struct {
	Group types.IDV7
	// Type is the kind of change, e.g. `project_group.updated`.
	Type string
	// Data identifies what changed; encoded as JSON.
	Data any
}

// PublishGroup publishes a live event of a project group in the
// transaction of the change, as [Instance.Publish] does for a project: an
// open group's events go to the whole workspace, a private group's to its
// members and the workspace admins. A deleted group's event is published
// before its row goes.
func (i *Instance) PublishGroup(ctx context.Context, tx pgx.Tx, e GroupEvent) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	scope, err := q.SelectProjectGroupLiveScope(ctx, e.Group)
	if err != nil {
		i.logger.Warn("failed to read the group of a live event", zap.Error(err))
		return db.Error(err)
	}
	var recipients []types.IDV7
	if scope.Private {
		if recipients, err = q.SelectPrivateProjectGroupAudience(
			ctx,
			&repository.SelectPrivateProjectGroupAudienceParams{
				GroupID: e.Group, Workspace: scope.Workspace,
			},
		); err != nil {
			i.logger.Warn("failed to read a private group's audience", zap.Error(err))
			return db.Error(err)
		}
		if len(recipients) == 0 {
			return nil
		}
	}
	payload, err := json.Marshal(e.Data)
	if err != nil {
		return fmt.Errorf("failed to encode live event: %w", err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelProjects,
		messages.NewProjectGroupEvent(scope.Workspace, e.Group, e.Type, payload, recipients),
		broker.WithTX(tx),
		broker.WithRoutingKey(scope.Workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish live event: %w", err)
	}
	EventsPublishedTotal.Inc(e.Type)
	return nil
}
