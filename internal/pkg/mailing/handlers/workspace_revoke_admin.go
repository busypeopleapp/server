//nolint:dupl // mirror of workspace_grant_admin.go: same lookups, the other mail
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

const workspaceRevokeAdminName = "send mail on workspace admin revoked"

func (i *Instance) workspaceRevokeAdminSubscription() subscription {
	return subscription{
		name:    workspaceRevokeAdminName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeWorkspaceRevokeAdmin,
		handler: i.handleWorkspaceRevokeAdmin,
	}
}

func (i *Instance) handleWorkspaceRevokeAdmin(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceRevokeAdmin](env)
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
		mail, err = mails.WorkspaceAdminRevoked(ctx, user, workspace)
	} else {
		mail, err = mails.InstanceAdminRevoked(ctx, user)
	}
	if err != nil {
		return fmt.Errorf("failed to build mail: %w", err)
	}

	if _, err = i.mailing.NewMail(ctx, mail, tx); err != nil {
		return fmt.Errorf("failed to enqueue mail: %w", err)
	}
	return nil
}
