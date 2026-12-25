package mails

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// ActivateOTTUsage is the usage of the one-time tokens that let invited
// people set their password and activate their account.
const ActivateOTTUsage = "activate"

// ActivationPath is the path of the web page activating an account with a
// one-time token, on the workspace's domain, with the account's language
// ([LocaleParam]).
func ActivationPath(token string, l i18n.Locale) string {
	return withLocale("/activate/"+url.PathEscape(token), l)
}

// Invitation is what an invitation says besides the workspace: who sent
// it (empty when unknown), the projects the person joins and the time zone
// to tell until when it is valid in.
type Invitation struct {
	Inviter  string
	Projects []string
	Zone     *time.Location
}

// WorkspaceInvitation returns the mail inviting a person who has no
// password yet to join a workspace, shown as a pass: its link lets them
// set one. It lists the projects they join, which send no mail of their
// own. It reuses the person's still valid activation token, so earlier
// invitations keep working.
func WorkspaceInvitation(
	ctx context.Context,
	auth Auth,
	user users.User,
	workspace workspaces.Workspace,
	invitation Invitation,
	tx ...pgx.Tx,
) (*mailing.Message, error) {
	inviter := invitation.Inviter
	l := user.Locale()

	tok, expires, err := auth.GetValidOneTimeToken(ctx, user.ID(), ActivateOTTUsage, tx...)
	if err != nil {
		return nil, fmt.Errorf("failed to get one time token: %w", err)
	}

	title := l.GetD(EMAILS_DOMAIN, "Welcome aboard")
	if name := firstName(ctx, user, workspace.ID()); name != "" {
		// @gettext:%s is the first name of the person invited
		title = l.GetD(EMAILS_DOMAIN, "Welcome aboard, %s", name)
	}
	// @gettext:%s is the workspace name
	lead := l.GetD(EMAILS_DOMAIN, `You have been invited to join the BusyPeople workspace "%s".`, workspace.Name())
	// @gettext:%s is the workspace name
	subject := l.GetD(EMAILS_DOMAIN, `You are invited to join "%s"`, workspace.Name())
	facts := make([]mailing.MessageFact, 0, 2)
	if inviter != "" {
		// @gettext:%s is the name of who invited
		lead = l.GetD(EMAILS_DOMAIN, "%s invited you. Set a password and you are in.", inviter)
		// @gettext:%s are who invited and the workspace name
		subject = l.GetD(EMAILS_DOMAIN, "%s invited you to %s", inviter, workspace.Name())
		facts = append(facts, mailing.MessageFact{Label: l.GetD(EMAILS_DOMAIN, "From"), Value: inviter})
	}
	facts = append(facts, mailing.MessageFact{
		Label: l.GetD(
			EMAILS_DOMAIN,
			"Valid until",
		),
		Value: i18n.FormatDateIn(l, expires, l.ShortDateTime(), invitation.Zone),
		Mono:  true,
	})

	data := completeMailVars(l, mailing.MessageData{
		Layout:      mailing.LayoutPass,
		PreviewText: l.GetDC(EMAILS_DOMAIN, "preview_text", "You have been invited to join a BusyPeople workspace"),
		Workspace:   header(workspace),
		Label:       l.GetD(EMAILS_DOMAIN, "Invitation"),
		Title:       title,
		Lead:        lead,
		Lines:       projectsLine(l, invitation.Projects),
		Facts:       facts,
		Action: &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Set my password"),
			Link: ActivationPath(tok, l),
		},
		Notes: []string{
			l.GetD(EMAILS_DOMAIN, "If you do not expect this invitation, please ignore this email."),
		},
		Help: helpActivate(l),
	})

	return &mailing.Message{
		Template:   "workspace_invitation",
		Recipient:  user.ID(),
		Workspace:  workspace.NullID(),
		Subject:    subject,
		Data:       &data,
		Expiration: expires,
	}, nil
}
