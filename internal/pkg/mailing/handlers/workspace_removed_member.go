package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const workspaceRemovedMemberName = "send mail on workspace member removed"

func (i *Instance) workspaceRemovedMemberSubscription() subscription {
	return subscription{
		name:    workspaceRemovedMemberName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeWorkspaceRemovedMember,
		handler: i.handleWorkspaceRemovedMember,
	}
}

func (i *Instance) handleWorkspaceRemovedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceRemovedMember](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}

	user, err := i.users.Get(ctx, msg.UserID, tx)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}

	workspace, err := i.workspaces.Get(ctx, msg.WorkspaceID, tx)
	if err != nil {
		return fmt.Errorf("failed to get workspace: %w", err)
	}

	mail, err := mails.WorkspaceRemoved(ctx, user, workspace)
	if err != nil {
		return fmt.Errorf("failed to build mail: %w", err)
	}

	if _, err = i.mailing.NewMail(ctx, mail, tx); err != nil {
		return fmt.Errorf("failed to enqueue mail: %w", err)
	}
	return nil
}
