package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const workspaceSettingsCutName = "send mail on workspace settings cut by the plan"

func (i *Instance) workspaceSettingsCutSubscription() subscription {
	return subscription{
		name:    workspaceSettingsCutName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeWorkspaceSettingsCut,
		handler: i.handleWorkspaceSettingsCut,
	}
}

// handleWorkspaceSettingsCut emails each admin of a workspace the settings
// a change of its plan turned off or lowered.
func (i *Instance) handleWorkspaceSettingsCut(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceSettingsCut](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	if len(msg.Admins) == 0 || len(msg.Settings) == 0 {
		return nil
	}
	workspace, err := i.workspaces.Get(ctx, msg.WorkspaceID, tx)
	if err != nil {
		return fmt.Errorf("failed to get workspace: %w", err)
	}
	for _, admin := range msg.Admins {
		user, errUser := i.users.Get(ctx, admin, tx)
		if errUser != nil {
			return fmt.Errorf("failed to get user: %w", errUser)
		}
		mail, errMail := mails.WorkspaceSettingsCut(ctx, user, workspace, msg.Settings)
		if errMail != nil {
			return fmt.Errorf("failed to build mail: %w", errMail)
		}
		if _, err = i.mailing.NewMail(ctx, mail, tx); err != nil {
			return fmt.Errorf("failed to enqueue mail: %w", err)
		}
	}
	return nil
}
