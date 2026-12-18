// Package handlers wires broker handlers that send mails on broker events.
package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// Module is the fx module for the mailing handlers.
var Module = fx.Module("mailing/handlers",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*broker.Instance),
			new(*mailing.Instance),
			new(*projects.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
		),
	)),
	fx.Invoke(RegisterHooks),
)

// Instance is the mailing handlers module instance.
type Instance struct {
	broker     Broker
	logger     *zap.Logger
	mailing    Mailing
	projects   Projects
	users      Users
	workspaces Workspaces
}

// New creates a new Instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	broker Broker,
	mailing Mailing,
	projects Projects,
	users Users,
	workspaces Workspaces,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		broker:     broker,
		logger:     log.ComponentLogger(logger, "mailing", "handlers"),
		mailing:    mailing,
		projects:   projects,
		users:      users,
		workspaces: workspaces,
	}
}

// RegisterHooks wires the module's broker subscriptions into the application
// lifecycle: handlers are registered on start and unregistered on stop. It is
// exported so external tests can drive registration/unregistration through an
// fxtest.Lifecycle without depending on the fx module graph (whose fx.From
// bridge requires concrete *Instance dependencies that cannot be mocked).
func RegisterHooks(lc fx.Lifecycle, i *Instance) {
	subs := i.subscriptions()

	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			for _, s := range subs {
				if err := i.broker.RegisterHandler(
					s.name,
					s.channel,
					s.msgType,
					i.skipIfDisabled(s.handler),
				); err != nil {
					return fmt.Errorf("failed to register %q handler: %w", s.name, err)
				}
			}
			return nil
		},
		OnStop: func(_ context.Context) error {
			for _, s := range subs {
				i.broker.UnregisterHandler(s.name, s.channel, s.msgType)
			}
			return nil
		},
	})
}

// subscription describes a broker handler owned by this module.
type subscription struct {
	name    string
	channel broker.Channel
	msgType messages.Type
	handler broker.MessageHandler
}

// subscriptions returns every broker subscription managed by this module.
func (i *Instance) subscriptions() []subscription {
	return []subscription{
		i.projectAddedMemberSubscription(),
		i.projectGrantAdminSubscription(),
		i.projectRemovedMemberSubscription(),
		i.projectRevokeAdminSubscription(),
		i.workspaceAddedMemberSubscription(),
		i.workspaceGrantAdminSubscription(),
		i.workspaceRemovedMemberSubscription(),
		i.workspaceRevokeAdminSubscription(),
		i.workspaceSettingsCutSubscription(),
	}
}

// skipIfDisabled returns a MessageHandler that no-ops when mailing is
// disabled, and otherwise delegates to the wrapped handler.
func (i *Instance) skipIfDisabled(h broker.MessageHandler) broker.MessageHandler {
	return func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
		if !i.mailing.Enabled(ctx) {
			return nil
		}
		return h(ctx, tx, env)
	}
}
