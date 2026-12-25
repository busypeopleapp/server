package mails

import (
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
)

// docsURL is the user documentation, which every mail links to: a page has
// the same path in each language, after the language's own.
const docsURL = "https://docs.busypeople.app/"

// docsDefaultLanguage is the language of the documentation for people whose
// language it is not written in.
const docsDefaultLanguage = "en"

// docsLink links to a page of the documentation (`start/sign-in`) in the
// language of `l`.
func docsLink(l i18n.Locale, page, text string) *mailing.MessageDataLink {
	language := docsDefaultLanguage
	switch l.Language() {
	case "en", "fr":
		language = l.Language()
	}
	return &mailing.MessageDataLink{Text: text, Link: docsURL + language + "/" + page + "/"}
}

func helpActivate(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "start/activate-your-account", l.GetD(EMAILS_DOMAIN, "How to activate your account"))
}

func helpGetSetUp(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "start/get-set-up", l.GetD(EMAILS_DOMAIN, "How to get started"))
}

func helpWhatIs(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "start/what-is-busypeople", l.GetD(EMAILS_DOMAIN, "What is BusyPeople?"))
}

func helpRecover(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "start/recover-your-password", l.GetD(EMAILS_DOMAIN, "How to recover your password"))
}

func helpWorkspaces(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "start/workspaces", l.GetD(EMAILS_DOMAIN, "How workspaces work"))
}

func helpCannotSignIn(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "fix/cannot-sign-in", l.GetD(EMAILS_DOMAIN, "What to do if you cannot sign in"))
}

func helpMissing(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "fix/something-is-missing", l.GetD(EMAILS_DOMAIN, "What to do if something is missing"))
}

func helpProtectAccount(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "account/protect-your-account", l.GetD(EMAILS_DOMAIN, "How to protect your account"))
}

func helpYourData(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "account/your-data", l.GetD(EMAILS_DOMAIN, "How to export or delete your data"))
}

func helpAnswerInvitation(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "calendar/answer-an-invitation", l.GetD(EMAILS_DOMAIN, "How to answer an invitation"))
}

func helpGuestCall(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "calls/invite-someone-external",
		l.GetD(EMAILS_DOMAIN, "How to join a call without an account"))
}

func helpGuestPage(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "documents/invite-someone-external",
		l.GetD(EMAILS_DOMAIN, "How to open a page without an account"))
}

func helpProjects(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "projects/create-a-project", l.GetD(EMAILS_DOMAIN, "How projects work"))
}

func helpWorkspaceAdmin(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "workspace/look-after-a-workspace", l.GetD(EMAILS_DOMAIN, "How to look after a workspace"))
}

func helpWorkspaceSettings(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "workspace/settings", l.GetD(EMAILS_DOMAIN, "How the workspace settings work"))
}

func helpInstanceAdmin(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "instance/look-after-an-instance", l.GetD(EMAILS_DOMAIN, "How to look after an instance"))
}

func helpNotifications(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "overview/choose-how-you-are-told",
		l.GetD(EMAILS_DOMAIN, "How to choose your notifications"))
}

func helpChatNotifications(l i18n.Locale) *mailing.MessageDataLink {
	return docsLink(l, "chats/notifications", l.GetD(EMAILS_DOMAIN, "How to choose which chats notify you"))
}
