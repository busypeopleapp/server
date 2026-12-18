package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const projectAddedMemberName = "send mail on project member added"

func (i *Instance) projectAddedMemberSubscription() subscription {
	return subscription{
		name:    projectAddedMemberName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeProjectAddedMember,
		handler: i.handleProjectAddedMember,
	}
}

func (i *Instance) handleProjectAddedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ProjectAddedMember](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	// Joined along with the workspace: the workspace's mail lists it.
	if msg.WithWorkspace {
		return nil
	}
	return i.sendProjectMail(ctx, tx, msg.ProjectID, msg.UserID, mails.ProjectAdded)
}
