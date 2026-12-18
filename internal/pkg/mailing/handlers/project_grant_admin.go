package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const projectGrantAdminName = "send mail on project admin granted"

func (i *Instance) projectGrantAdminSubscription() subscription {
	return subscription{
		name:    projectGrantAdminName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeProjectGrantAdmin,
		handler: i.handleProjectGrantAdmin,
	}
}

func (i *Instance) handleProjectGrantAdmin(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectGrantAdmin](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	return i.sendProjectMail(ctx, tx, msg.ProjectID, msg.UserID, mails.ProjectAdminGranted)
}
