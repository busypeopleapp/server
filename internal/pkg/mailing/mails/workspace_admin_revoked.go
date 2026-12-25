package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// WorkspaceAdminRevoked returns the mail message notifying a user that their
// administrator privileges on a workspace have been revoked. The user remains
// a member of the workspace.
func WorkspaceAdminRevoked(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You are no longer a workspace administrator",
		),
		Workspace: header(workspace),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `You are no longer an administrator of "%s"`, workspace.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You remain a member of this workspace and can still access its content."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the workspace"),
			Link: "/",
		},
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you think this is an error, please contact a workspace administrator.",
			),
		},
		Help: helpWorkspaces(l),
	})
	return &mailing.Message{
		Template:  "workspace_admin_revoked",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `You are no longer an administrator of "%s"`, workspace.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
