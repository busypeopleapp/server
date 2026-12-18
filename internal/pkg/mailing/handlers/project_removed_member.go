package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const projectRemovedMemberName = "send mail on project member removed"

func (i *Instance) projectRemovedMemberSubscription() subscription {
	return subscription{
		name:    projectRemovedMemberName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeProjectRemovedMember,
		handler: i.handleProjectRemovedMember,
	}
}

func (i *Instance) handleProjectRemovedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectRemovedMember](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	return i.sendProjectMail(ctx, tx, msg.ProjectID, msg.UserID, mails.ProjectRemoved)
}
