package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing/mails"
)

const workspaceAddedMemberName = "send mail on workspace member added"

func (i *Instance) workspaceAddedMemberSubscription() subscription {
	return subscription{
		name:    workspaceAddedMemberName,
		channel: broker.ChannelNormal,
		msgType: messages.TypeWorkspaceAddedMember,
		handler: i.handleWorkspaceAddedMember,
	}
}

func (i *Instance) handleWorkspaceAddedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceAddedMember](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}

	user, err := i.users.Get(ctx, msg.UserID, tx)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}
	// Someone without a password yet is sent an invitation to choose one
	// instead, by whoever added them.
	if !user.HasPassword() {
		return nil
	}

	workspace, err := i.workspaces.Get(ctx, msg.WorkspaceID, tx)
	if err != nil {
		return fmt.Errorf("failed to get workspace: %w", err)
	}

	list, err := i.projects.GetUserProjectsInWorkspace(ctx, user.ID(), workspace.ID(), tx)
	if err != nil {
		return fmt.Errorf("failed to list the member's projects: %w", err)
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		if p.ArchivedAt() == nil {
			names = append(names, p.Name())
		}
	}

	mail, err := mails.WorkspaceAdded(ctx, user, workspace, names)
	if err != nil {
		return fmt.Errorf("failed to build mail: %w", err)
	}

	if _, err = i.mailing.NewMail(ctx, mail, tx); err != nil {
		return fmt.Errorf("failed to enqueue mail: %w", err)
	}
	return nil
}
