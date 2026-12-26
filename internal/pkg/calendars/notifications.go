package calendars

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

const (
	// NotificationInvitation notifies members invited to an event, by its
	// organizer.
	NotificationInvitation = "calendar.invitation"
	// NotificationAnswer notifies the organizer of an event of an
	// attendee's answer, refreshed when they change it.
	NotificationAnswer = "calendar.answer"
	// NotificationGuestWaiting notifies the organizer of an event that
	// someone invited by email waits in its call, once per occurrence.
	NotificationGuestWaiting = "calendar.guest_waiting"
)

// DescribeInvitation reads a [NotificationInvitation] in an email.
func (i *Instance) DescribeInvitation(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data invitationData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	title, ok := i.eventTitle(ctx, tx, n.Workspace, data.Event)
	if !ok {
		return notifications.EmailLine{}, false
	}
	if actor == "" {
		return eventLine(l, title, l.Get("Invitation to %s", title)), true
	}
	return eventLine(l, title, l.Get("%s invited you to %s", actor, title)), true
}

// DescribeAnswer reads a [NotificationAnswer] in an email.
func (i *Instance) DescribeAnswer(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data answerData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	title, ok := i.eventTitle(ctx, tx, n.Workspace, data.Event)
	if !ok {
		return notifications.EmailLine{}, false
	}
	if data.External != nil {
		actor = data.External.Email
	}
	switch data.Answer {
	case repository.CalendarAnswerAccepted:
		return eventLine(l, title, l.Get("%s accepted %s", actor, title)), true
	case repository.CalendarAnswerDeclined:
		return eventLine(l, title, l.Get("%s declined %s", actor, title)), true
	case repository.CalendarAnswerTentative:
		return eventLine(l, title, l.Get("%s answered maybe to %s", actor, title)), true
	case repository.CalendarAnswerNeedsAction:
	}
	return notifications.EmailLine{}, false
}

// DescribeGuestWaiting reads a [NotificationGuestWaiting] in an email.
func (i *Instance) DescribeGuestWaiting(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	_ string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data guestWaitingData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	title, ok := i.eventTitle(ctx, tx, n.Workspace, data.Event)
	if !ok {
		return notifications.EmailLine{}, false
	}
	return eventLine(l, title, l.Get("%s was waiting in the call of %s", data.External.Email, title)), true
}

// GuestWaiting notifies the organizer of an event that someone invited by
// email waits in its call, nobody from the workspace being in it: once per
// guest and occurrence. A guest reading the call again while they wait is
// let go at once, for [guestWaitingThrottle], through the cache.
func (i *Instance) GuestWaiting(ctx context.Context, g guests.WaitingGuest) error {
	if i.cache.Incr(ctx, fmt.Sprintf("calendars_guest_waiting:%s:%s:%d", g.Event, g.Guest, g.Occurrence.Unix()),
		guestWaitingThrottle) > 1 {
		return nil
	}
	o, err := i.begin(ctx)
	if err != nil {
		return err
	}
	defer i.rollback(ctx, o)
	row, err := o.q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: g.Workspace, ID: g.Event})
	if db.IsErrNotFound(err) {
		return nil
	}
	if err != nil {
		return i.dbErr("load an event", err)
	}
	e := eventFromDB(row)
	if e.CreatedBy == nil {
		return nil
	}
	external, err := i.external(ctx, o.q, g.Workspace, []types.IDV7{g.Event})
	if err != nil {
		return err
	}
	n := slices.IndexFunc(external[g.Event], func(a ExternalAttendee) bool { return a.Email == g.Email })
	if n < 0 {
		return nil
	}
	a := external[g.Event][n]
	d := guestWaitingData{Event: e.ID, Calendar: e.Calendar, External: externalData{ID: a.ID, Email: a.Email}}
	if e.Recurrence != "" {
		d.Occurrence = &g.Occurrence
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if _, err = i.notifications.Notify(ctx, o.tx, notifications.NotifyParams{
		Workspace: e.Workspace, Users: []types.IDV7{*e.CreatedBy}, Kind: NotificationGuestWaiting, Data: data,
		Key: fmt.Sprintf("%s:%s:%s:%d", NotificationGuestWaiting, e.ID, a.ID, g.Occurrence.Unix()),
	}); err != nil {
		return fmt.Errorf("failed to notify a guest waiting: %w", err)
	}
	return i.commit(ctx, o)
}

// guestWaitingThrottle is how long a guest waiting is not looked at again,
// while they read the call over and over.
const guestWaitingThrottle = 5 * time.Minute

// invitationData is what a [NotificationInvitation] concerns.
type invitationData struct {
	Event    types.IDV7 `json:"event"`
	Calendar types.IDV7 `json:"calendar"`
}

// answerData is what a [NotificationAnswer] concerns: the event, the
// attendee, their answer, and the occurrence of a series they answered
// for, when not all of it.
type answerData struct {
	Event    types.IDV7  `json:"event"`
	Calendar types.IDV7  `json:"calendar"`
	Attendee *types.IDV7 `json:"attendee,omitempty"`
	// External is who answered by link, instead of a member.
	External   *externalData             `json:"external,omitempty"`
	Answer     repository.CalendarAnswer `json:"answer"`
	Occurrence *time.Time                `json:"occurrence,omitempty"`
}

// externalData is someone invited by email.
type externalData struct {
	ID    types.IDV7 `json:"id"`
	Email string     `json:"email"`
}

// guestWaitingData is what a [NotificationGuestWaiting] concerns: the
// event, who waits, and the occurrence of a series they wait in.
type guestWaitingData struct {
	Event      types.IDV7   `json:"event"`
	Calendar   types.IDV7   `json:"calendar"`
	External   externalData `json:"external"`
	Occurrence *time.Time   `json:"occurrence,omitempty"`
}

// registerDescribers tells notifications how the calendars' kinds read in
// emails.
func registerDescribers(i *Instance) {
	i.notifications.RegisterDescriber(NotificationInvitation, i.DescribeInvitation)
	i.notifications.RegisterDescriber(NotificationAnswer, i.DescribeAnswer)
	i.notifications.RegisterDescriber(NotificationGuestWaiting, i.DescribeGuestWaiting)
}

// notifyInvited notifies members invited to an event, in the transaction
// of the change; one invited again has their notification refreshed. A bot
// that joins calls has none: its integration is told.
func (i *Instance) notifyInvited(ctx context.Context, o *op, e Event, users []types.IDV7, actor Actor) error {
	if len(users) == 0 {
		return nil
	}
	if err := i.integrations.Publish(ctx, o.tx, integrationevents.Change{
		Workspace: e.Workspace, Type: integrationevents.EventInvited, Actor: &actor.User,
		Scope: &e.Calendar, Object: e.ID, Users: users,
	}); err != nil {
		return err
	}
	people, _, err := i.splitBots(ctx, o, e.Workspace, users)
	if err != nil || len(people) == 0 {
		return err
	}
	data, err := json.Marshal(invitationData{Event: e.ID, Calendar: e.Calendar})
	if err != nil {
		return err
	}
	if _, err = i.notifications.Notify(ctx, o.tx, notifications.NotifyParams{
		Workspace: e.Workspace, Users: people, Kind: NotificationInvitation, Data: data,
		Key: fmt.Sprintf("%s:%s", NotificationInvitation, e.ID), Actor: &actor.User, Refresh: true,
	}); err != nil {
		return fmt.Errorf("failed to notify an invitation: %w", err)
	}
	return nil
}

// notifyAnswer notifies the organizer of an event of an attendee's answer
// (to the occurrence at `occurrence`, or all of it), in the transaction of
// the answer: one notification per attendee and occurrence, refreshed when
// they change it. An organizer answering their own event is not notified.
func (i *Instance) notifyAnswer(
	ctx context.Context,
	tx pgx.Tx,
	e Event,
	occurrence *time.Time,
	answer repository.CalendarAnswer,
	actor Actor,
) error {
	if e.CreatedBy == nil || *e.CreatedBy == actor.User {
		return nil
	}
	data, err := json.Marshal(answerData{
		Event: e.ID, Calendar: e.Calendar, Attendee: &actor.User, Answer: answer, Occurrence: occurrence,
	})
	if err != nil {
		return err
	}
	key := fmt.Sprintf("%s:%s:%s", NotificationAnswer, e.ID, actor.User)
	if occurrence != nil {
		key = fmt.Sprintf("%s:%d", key, occurrence.Unix())
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: e.Workspace, Users: []types.IDV7{*e.CreatedBy}, Kind: NotificationAnswer, Data: data,
		Key: key, Actor: &actor.User, Refresh: true,
	}); err != nil {
		return fmt.Errorf("failed to notify an answer: %w", err)
	}
	return nil
}

// notifyExternalAnswer notifies the organizer of an event of the answer of
// someone invited by email, as [Instance.notifyAnswer] does for a member.
func (i *Instance) notifyExternalAnswer(
	ctx context.Context,
	tx pgx.Tx,
	e Event,
	a *repository.CalendarsExternalAttendee,
) error {
	if e.CreatedBy == nil {
		return nil
	}
	data, err := json.Marshal(answerData{
		Event: e.ID, Calendar: e.Calendar, External: &externalData{ID: a.ID, Email: a.Email}, Answer: a.Answer,
	})
	if err != nil {
		return err
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: e.Workspace, Users: []types.IDV7{*e.CreatedBy}, Kind: NotificationAnswer, Data: data,
		Key: fmt.Sprintf("%s:%s:%s", NotificationAnswer, e.ID, a.ID), Refresh: true,
	}); err != nil {
		return fmt.Errorf("failed to notify an answer: %w", err)
	}
	return nil
}

// eventTitle is the title of an event, for a notification's email line.
func (i *Instance) eventTitle(ctx context.Context, tx pgx.Tx, workspace, id types.IDV7) (string, bool) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx).SelectCalendarEvent(ctx,
		&repository.SelectCalendarEventParams{Workspace: workspace, ID: id})
	if err != nil {
		return "", false
	}
	return row.Title, true
}

// eventLine is a line about an event in a notifications email.
func eventLine(l i18n.Locale, title, text string) notifications.EmailLine {
	return notifications.EmailLine{Kind: mailing.ItemEvent, Text: text, Subject: title, Place: l.Get("Calendar")}
}
