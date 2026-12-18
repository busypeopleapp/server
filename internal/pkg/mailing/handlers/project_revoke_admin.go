package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const projectRevokeAdminName = "send mail on project admin revoked"

func (i *Instance) projectRevokeAdminSubscription() subscription {
	return subscription{
		name:    projectRevokeAdminName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeProjectRevokeAdmin,
		handler: i.handleProjectRevokeAdmin,
	}
}

func (i *Instance) handleProjectRevokeAdmin(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectRevokeAdmin](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	return i.sendProjectMail(ctx, tx, msg.ProjectID, msg.UserID, mails.ProjectAdminRevoked)
}
