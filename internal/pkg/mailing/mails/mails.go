// Package mails provides the mail message builders.
package mails

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// remember to update go/cmd/xgettext/main.go when adding here.
const (
	// EMAILS_DOMAIN is the i18n domain for the mails.
	//
	//nolint:revive,staticcheck // Exception for xgettext
	EMAILS_DOMAIN = "mails"
)

// ItemTime is when something happened, for a row of a mail, in `loc`: its
// time when it is on the day of `now`, else its date.
func ItemTime(l i18n.Locale, at, now time.Time, loc *time.Location) string {
	at, now = at.In(loc), now.In(loc)
	y1, m1, d1 := at.Date()
	y2, m2, d2 := now.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return at.Format("15:04")
	}
	return l.FormatDate(at, l.ShortDate())
}

// LocaleParam is the query parameter of a link opened before signing in
// (an invitation, a password reset) that gives the recipient's language
// (`fr_FR`), for the page to show in it.
const LocaleParam = "locale"

// header is the workspace in a mail's header.
func header(w workspaces.Workspace) *mailing.MessageWorkspace {
	return headerNamed(w.Name())
}

// headerNamed is a workspace in a mail's header, by name: one that may be
// gone.
func headerNamed(name string) *mailing.MessageWorkspace {
	first, _ := utf8.DecodeRuneInString(name)
	initial := ""
	if first != utf8.RuneError {
		initial = string(unicode.ToUpper(first))
	}
	return &mailing.MessageWorkspace{Name: name, Initial: initial}
}

// firstName is the recipient's first name in a workspace (or their
// instance one), empty without one.
func firstName(ctx context.Context, usr users.User, workspace ...types.IDV7) string {
	var ws types.NullIDV7
	if len(workspace) > 0 {
		ws = types.NewNullIDV7FromIDV7(&workspace[0])
	}
	names, err := usr.GetNames(ctx, ws)
	if err != nil || names.FirstName == nil {
		return ""
	}
	return *names.FirstName
}

// completeMailVars fills what every mail has: its language, the help
// above the written-out link, the footer.
func completeMailVars(l i18n.Locale, vars mailing.MessageData) mailing.MessageData {
	vars.Lang = l.Language()
	if vars.ButtonHelp == "" {
		vars.ButtonHelp = l.GetD(EMAILS_DOMAIN, "Button not working? Paste this link in your browser:")
	}
	if vars.ContactPreferences.Link == "" || vars.ContactPreferences.Text == "" {
		vars.ContactPreferences = mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Manage my email preferences"),
			Link: "/contact",
		}
	}
	if vars.LegalText == "" {
		vars.LegalText = l.GetD(EMAILS_DOMAIN, "BusyPeople - 60 rue François 1er - 75008 Paris - France")
	}
	return vars
}

// withLocale adds the recipient's language to a link opened before
// signing in ([LocaleParam]).
func withLocale(path string, l i18n.Locale) string {
	return path + "?" + LocaleParam + "=" + url.QueryEscape(string(l.Code()))
}

// projectsLine tells the projects someone joins along with a workspace,
// none without any.
func projectsLine(l i18n.Locale, projects []string) []string {
	if len(projects) == 0 {
		return nil
	}
	// @gettext:%s is the list of project names
	return []string{l.GetDN(EMAILS_DOMAIN, "You are a member of the project %s.",
		"You are a member of the projects %s.", len(projects), strings.Join(projects, ", "))}
}

// securityMail is a notice of a change to how an account signs in, which
// the user did, or should know about: its title is its subject.
func securityMail(
	l i18n.Locale,
	user users.User,
	workspace types.NullIDV7,
	template, preview, title, lead, note string,
) *mailing.Message {
	data := completeMailVars(l, mailing.MessageData{
		PreviewText: preview,
		Title:       title,
		Lead:        lead,
		Notes:       []string{note},
	})
	return &mailing.Message{
		Template:   template,
		Recipient:  user.ID(),
		Workspace:  workspace,
		Subject:    title,
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}
}
