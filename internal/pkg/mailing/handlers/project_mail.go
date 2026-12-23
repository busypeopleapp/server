package handlers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// projectMailBuilder is the shape of a mail builder in
// `internal/pkg/mailing/mails` for project-scoped events.
type projectMailBuilder = func(
	ctx context.Context,
	user users.User,
	project mails.Project,
	workspace workspaces.Workspace,
) (*mailing.Message, error)

// sendProjectMail loads the user, project, and the project's owning
// workspace, builds the mail via `build`, and enqueues it; nothing for a
// user who has not set their account (no password) yet. The four
// project broker handlers (added/removed member, granted/revoked admin)
// only differ in the envelope they parse and the mail builder they
// pick — sharing this body avoids fan-out copies that would trip the
// `dupl` linter and drift independently.
func (i *Instance) sendProjectMail(
	ctx context.Context,
	tx pgx.Tx,
	projectID, userID types.IDV7,
	build projectMailBuilder,
) error {
	user, err := i.users.Get(ctx, userID, tx)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}
	// Someone who has not set their account yet gets no project mail:
	// their invitation tells what they join.
	if !user.HasPassword() {
		return nil
	}

	project, err := i.projects.Get(ctx, projectID, tx)
	if err != nil {
		return fmt.Errorf("failed to get project: %w", err)
	}

	workspace, err := i.workspaces.Get(ctx, project.Workspace(), tx)
	if err != nil {
		return fmt.Errorf("failed to get workspace: %w", err)
	}

	mail, err := build(ctx, user, project, workspace)
	if err != nil {
		return fmt.Errorf("failed to build mail: %w", err)
	}

	if _, err = i.mailing.NewMail(ctx, mail, tx); err != nil {
		return fmt.Errorf("failed to enqueue mail: %w", err)
	}
	return nil
}
