package mails

import (
	"context"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// CalendarMailKind is why an attendee is told about an event.
type CalendarMailKind int

const (
	// CalendarInvited tells an attendee they are invited.
	CalendarInvited CalendarMailKind = iota
	// CalendarUpdated tells an attendee the event changed.
	CalendarUpdated
	// CalendarCancelled tells an attendee the event, some occurrences, or
	// their invitation, are cancelled.
	CalendarCancelled
)

// CalendarMailEvent is what a calendar mail says of an event.
type CalendarMailEvent struct {
	ID types.IDV7
	// Calendar is the recipient's calendar showing the event (their
	// default one), which the links open.
	Calendar  types.IDV7
	Title     string
	Organizer string
	// When is the event's time, or the occurrence's, ready to read.
	When     string
	Location string
	// Repeats tells a series.
	Repeats bool
	// AnswerAgain tells the time changed and the answers were cleared.
	AnswerAgain bool
	// CallToken is the secret of the link to the event's call, for someone
	// invited by email who may join it from now on; empty otherwise.
	CallToken string
}

// CalendarEvent returns the mail telling an attendee they are invited to
// an event, that it changed, or that it is cancelled.
func CalendarEvent(
	_ context.Context,
	user users.User,
	workspace workspaces.Workspace,
	kind CalendarMailKind,
	e CalendarMailEvent,
) (*mailing.Message, error) {
	l := user.Locale()
	subject, data, err := calendarMail(l, workspace, kind, e)
	if err != nil {
		return nil, err
	}
	data.Action = &mailing.MessageDataLink{
		Text: l.GetD(EMAILS_DOMAIN, "Answer"),
		Link: fmt.Sprintf("/calendar/%s/events/%s", e.Calendar, e.ID),
	}
	if kind == CalendarCancelled {
		data.Action = &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Open the calendar"),
			Link: fmt.Sprintf("/calendar/%s", e.Calendar),
		}
	}
	data = completeMailVars(l, data)
	return &mailing.Message{
		Template:   "calendar_event",
		Recipient:  user.ID(),
		Workspace:  workspace.NullID(),
		Subject:    subject,
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}

// CalendarExternalEvent returns the mail telling someone invited by email,
// without an account, the same as [CalendarEvent]: with the links to
// answer (`token` is their secret), but for a cancellation, and the event
// as a calendar file. It is in the language of `l`, the organizer's.
func CalendarExternalEvent(
	l i18n.Locale,
	workspace workspaces.Workspace,
	kind CalendarMailKind,
	email, token, calendar string,
	e CalendarMailEvent,
) (*mailing.Message, error) {
	subject, data, err := calendarMail(l, workspace, kind, e)
	if err != nil {
		return nil, err
	}
	data.Calendar = calendar
	if kind != CalendarCancelled {
		link := withLocale("/guest/event", l) + "#t=" + token + "&a="
		data.Choices = []mailing.MessageDataLink{
			{Text: l.GetDC(EMAILS_DOMAIN, "answer to an invitation", "Yes"), Link: link + "yes"},
			{Text: l.GetDC(EMAILS_DOMAIN, "answer to an invitation", "Maybe"), Link: link + "maybe"},
			{Text: l.GetDC(EMAILS_DOMAIN, "answer to an invitation", "No"), Link: link + "no"},
		}
		data.Notes = []string{
			l.GetD(
				EMAILS_DOMAIN,
				"You can answer without an account, and change your answer later with the same links.",
			),
			l.GetD(EMAILS_DOMAIN, "If you do not expect this invitation, please ignore this email."),
		}
	}
	if e.CallToken != "" {
		data.Lines = append(data.Lines,
			l.GetD(EMAILS_DOMAIN, "It has a call: join it with your own link, from the start of the event."))
		data.Action = &mailing.MessageDataLink{
			Text: l.GetD(EMAILS_DOMAIN, "Join the call"),
			Link: GuestCallLink(l, e.CallToken),
		}
		data.Notes = append(data.Notes, l.GetD(EMAILS_DOMAIN, "These links are yours: please do not forward them."))
	}
	data = completeMailVars(l, data)
	data.ContactPreferences = mailing.MessageDataLink{}
	return &mailing.Message{
		Template:   "calendar_external_event",
		Address:    email,
		Workspace:  workspace.NullID(),
		Subject:    subject,
		Data:       &data,
		Expiration: time.Now().Add(7 * 24 * time.Hour),
	}, nil
}

// calendarMail is what every calendar mail says of an event, with its
// subject.
func calendarMail(
	l i18n.Locale,
	workspace workspaces.Workspace,
	kind CalendarMailKind,
	e CalendarMailEvent,
) (string, mailing.MessageData, error) {
	var subject, preview, intro string
	switch kind {
	case CalendarInvited:
		// @gettext:%s is the event title
		subject = l.GetD(EMAILS_DOMAIN, `Invitation: "%s"`, e.Title)
		preview = l.GetDC(EMAILS_DOMAIN, "preview_text", "You are invited to an event")
		// @gettext:%s are the organizer and the event title
		intro = l.GetD(EMAILS_DOMAIN, `%s invites you to "%s".`, e.Organizer, e.Title)
	case CalendarUpdated:
		// @gettext:%s is the event title
		subject = l.GetD(EMAILS_DOMAIN, `Updated: "%s"`, e.Title)
		preview = l.GetDC(EMAILS_DOMAIN, "preview_text", "An event you are invited to changed")
		// @gettext:%s are the organizer and the event title
		intro = l.GetD(EMAILS_DOMAIN, `%s changed "%s".`, e.Organizer, e.Title)
	case CalendarCancelled:
		// @gettext:%s is the event title
		subject = l.GetD(EMAILS_DOMAIN, `Cancelled: "%s"`, e.Title)
		preview = l.GetDC(EMAILS_DOMAIN, "preview_text", "An event you were invited to is cancelled")
		// @gettext:%s are the organizer and the event title
		intro = l.GetD(EMAILS_DOMAIN, `%s cancelled "%s".`, e.Organizer, e.Title)
	default:
		return "", mailing.MessageData{}, fmt.Errorf("unknown calendar mail kind %d", kind)
	}
	facts := []mailing.MessageFact{{Label: l.GetD(EMAILS_DOMAIN, "When"), Value: e.When}}
	if e.Location != "" {
		facts = append(facts, mailing.MessageFact{Label: l.GetD(EMAILS_DOMAIN, "Where"), Value: e.Location})
	}
	if e.Organizer != "" {
		facts = append(facts, mailing.MessageFact{Label: l.GetD(EMAILS_DOMAIN, "Organizer"), Value: e.Organizer})
	}
	var lines []string
	if e.Repeats {
		lines = append(lines, l.GetD(EMAILS_DOMAIN, "It repeats."))
	}
	if e.AnswerAgain {
		lines = append(lines, l.GetD(EMAILS_DOMAIN, "The time changed: please answer again."))
	}
	return subject, mailing.MessageData{
		PreviewText: preview,
		Workspace:   header(workspace),
		Title:       intro,
		Lines:       lines,
		Facts:       facts,
	}, nil
}
