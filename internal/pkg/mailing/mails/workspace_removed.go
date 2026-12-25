package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// WorkspaceRemoved returns the mail message notifying a user that they have
// been removed from a workspace.
func WorkspaceRemoved(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You have been removed from a workspace",
		),
		Workspace: header(workspace),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `You have been removed from "%s"`, workspace.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You no longer have access to its content."),
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you think this is an error, please contact the workspace administrator.",
			),
		},
		Help: helpMissing(l),
	})
	return &mailing.Message{
		Template:  "workspace_removed",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `You have been removed from "%s"`, workspace.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
