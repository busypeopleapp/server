package mails

import (
	"context"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// ProjectAdminGranted returns the mail message notifying a user that they
// have been granted administrator privileges on a project.
func ProjectAdminGranted(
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
			"You are now a project administrator",
		),
		Workspace: header(workspace),
		// @gettext:%s is the project name
		Title: l.GetD(EMAILS_DOMAIN, `You are now an administrator of "%s"`, project.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You can now manage members and admins of this project."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the project"),
			Link: fmt.Sprintf("/projects/%s", project.ID()),
		},
	})
	return &mailing.Message{
		Template:  "project_admin_granted",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the project name
		Subject:    l.GetD(EMAILS_DOMAIN, `You are now an administrator of "%s"`, project.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
