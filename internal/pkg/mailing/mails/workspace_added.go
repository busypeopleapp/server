package mails

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// WorkspaceAdded returns the mail message notifying a user that they have
// been added as a member of a workspace, listing the projects they are a
// member of in it (those joined with it send no mail of their own).
func WorkspaceAdded(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
	projects []string,
) (*mailing.Message, error) {
	l := user.Locale()

	data := completeMailVars(l, mailing.MessageData{
		PreviewText: l.GetDC(
			EMAILS_DOMAIN,
			"preview_text",
			"You have been added to a workspace",
		),
		Workspace: header(workspace),
		// @gettext:%s is the workspace name
		Title: l.GetD(EMAILS_DOMAIN, `You have been added to "%s"`, workspace.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You can now open its chats, projects and documents."),
		Lines: projectsLine(l, projects),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the workspace"),
			Link: "/",
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "If you do not recognize this workspace, please ignore this email."),
		},
		Help: helpWorkspaces(l),
	})
	return &mailing.Message{
		Template:  "workspace_added",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the workspace name
		Subject:    l.GetD(EMAILS_DOMAIN, `You have been added to "%s"`, workspace.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
