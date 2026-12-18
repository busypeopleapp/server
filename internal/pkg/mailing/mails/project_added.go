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

// ProjectAdded returns the mail message notifying a user that they have
// been added as a member of a project. `workspace` is the project's
// owning workspace and is used to scope the recipient's name lookup
// (workspace-specific name overrides the instance-level one) and to
// thread the email under the correct workspace context.
func ProjectAdded(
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
			"You have been added to a project",
		),
		Workspace: header(workspace),
		// @gettext:%s is the project name
		Title: l.GetD(EMAILS_DOMAIN, `You have been added to "%s"`, project.Name()),
		Lead:  l.GetD(EMAILS_DOMAIN, "You can now open its tasks, boards and documents."),
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the project"),
			Link: fmt.Sprintf("/projects/%s", project.ID()),
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "If you do not recognize this project, please ignore this email."),
		},
	})
	return &mailing.Message{
		Template:  "project_added",
		Recipient: user.ID(),
		Workspace: workspace.NullID(),
		// @gettext:%s is the project name
		Subject:    l.GetD(EMAILS_DOMAIN, `You have been added to "%s"`, project.Name()),
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}
