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

// ProjectAdminRevoked returns the mail message notifying a user that
// their administrator privileges on a project have been revoked. The
// user remains a project member.
func ProjectAdminRevoked(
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
			"You are no longer a project administrator",
		),
		Workspace: header(workspace),
		// @gettext:%s is the project name
		Title: l.GetD(EMAILS_DOMAIN, `You are no longer an administrator of "%s"`, project.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You remain a member of this project and can still access its content."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the project"),
			Link: fmt.Sprintf("/projects/%s", project.ID()),
		},
		Notes: []string{
			l.GetD(
				EMAILS_DOMAIN,
				"If you think this is an error, please contact a project administrator.",
			),
		},
	})
	return &mailing.Message{
		Template:  "project_admin_revoked",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the project name
		Subject:    l.GetD(EMAILS_DOMAIN, `You are no longer an administrator of "%s"`, project.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
