package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// ProjectRemoved returns the mail message notifying a user that they
// have been removed from a project. The user remains a workspace
// member; only project access is gone.
func ProjectRemoved(
	_ context.Context,
	user users.User,
	project projects.Project,
	workspace workspaces.Workspace,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You have been removed from a project",
		),
		Workspace: header(workspace),
		// @gettext:%s is the project name
		Title: l.GetD(EMAILS_DOMAIN, `You have been removed from "%s"`, project.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You no longer have access to its content."),
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you think this is an error, please contact a project administrator.",
			),
		},
	})
	return &mailing.Message{
		Template:  "project_removed",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the project name
		Subject:    l.GetD(EMAILS_DOMAIN, `You have been removed from "%s"`, project.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
