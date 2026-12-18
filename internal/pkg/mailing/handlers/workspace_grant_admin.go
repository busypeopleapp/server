//nolint:dupl // mirror of workspace_revoke_admin.go: same lookups, the other mail
package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const workspaceGrantAdminName = "send mail on workspace admin granted"

func (i *Instance) workspaceGrantAdminSubscription() subscription {
	return subscription{
		name:    workspaceGrantAdminName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeWorkspaceGrantAdmin,
		handler: i.handleWorkspaceGrantAdmin,
	}
}

func (i *Instance) handleWorkspaceGrantAdmin(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceGrantAdmin](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}

	user, err := i.users.Get(ctx, msg.UserID, tx)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}

	var mail *mailing.Message
	if msg.WorkspaceID.Valid {
		workspace, errWs := i.workspaces.Get(ctx, msg.WorkspaceID.IDV7, tx)
		if errWs != nil {
			return fmt.Errorf("failed to get workspace: %w", errWs)
		}
		mail, err = mails.WorkspaceAdminGranted(ctx, user, workspace)
	} else {
		mail, err = mails.InstanceAdminGranted(ctx, user)
	}
	if err != nil {
		return fmt.Errorf("failed to build mail: %w", err)
	}

	if _, err = i.mailing.NewMail(ctx, mail, tx); err != nil {
		return fmt.Errorf("failed to enqueue mail: %w", err)
	}
	return nil
}
