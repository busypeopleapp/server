package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// WorkspaceAdminGranted returns the mail message notifying a user that they
// have been granted administrator privileges on a workspace.
func WorkspaceAdminGranted(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You are now a workspace administrator",
		),
		Workspace: header(workspace),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `You are now an administrator of "%s"`, workspace.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You can now manage members, settings and content of this workspace."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the workspace"),
			Link: "/",
		},
		Help: helpWorkspaceAdmin(l),
	})
	return &mailing.Message{
		Template:  "workspace_admin_granted",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `You are now an administrator of "%s"`, workspace.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
