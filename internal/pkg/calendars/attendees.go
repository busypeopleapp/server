package calendars

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// Limits of invitations.
const (
	// MaxAttendees is the most people invited to an event, a bot that joins
	// calls left out.
	MaxAttendees = 100
	// MaxAnswerCommentLength bounds the comment of an answer, in
	// characters.
	MaxAnswerCommentLength = 500
)

var (
	// ErrInvalidAttendees is returned for attendees who are not active
	// members of the workspace, more than [MaxAttendees], or changed
	// another way than with the whole event.
	ErrInvalidAttendees = errors.New("invalid attendees")
	// ErrNotInvited is returned when answering an event the actor is not
	// invited to.
	ErrNotInvited = errors.New("not invited")
	// ErrInvalidAnswer is returned for an answer other than accepted,
	// tentative and declined, or a too long comment.
	ErrInvalidAnswer = errors.New("invalid answer")
)

// EventEventAnswered tells an attendee answered.
const EventEventAnswered = "event.answered"

// Attendee is someone invited to an event, and their answer to all of it.
type Attendee struct {
	User       types.IDV7
	Answer     repository.CalendarAnswer
	Comment    string
	AnsweredAt *time.Time
	// Hidden tells they took the invitation out of their calendar
	// (declining it).
	Hidden bool
}

// OccurrenceAnswer is an attendee's answer to one occurrence of a series.
type OccurrenceAnswer struct {
	User       types.IDV7
	Occurrence time.Time
	Answer     repository.CalendarAnswer
	Comment    string
	AnsweredAt *time.Time
}

// Answer records the actor's answer to an event they are invited to: to
// all of it, or to the occurrence of a series starting at `occurrence`.
// Answering shows an invitation the actor had removed again.
func (i *Instance) Answer(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	answer repository.CalendarAnswer,
	comment string,
	actor Actor,
) (Event, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Event{}, err
	}
	if answer == repository.CalendarAnswerNeedsAction || !answer.Valid() ||
		utf8.RuneCountInString(comment) > MaxAnswerCommentLength {
		return Event{}, ErrInvalidAnswer
	}
	o, err := i.begin(ctx)
	if err != nil {
		return Event{}, err
	}
	defer i.rollback(ctx, o)
	q := o.q

	series, occurrence, err := i.invitedTo(ctx, q, workspace, id, occurrence, actor)
	if err != nil {
		return Event{}, err
	}
	if occurrence == nil {
		_, err = q.AnswerEvent(ctx, &repository.AnswerEventParams{
			Workspace: workspace, Event: series.ID, UserID: actor.User, Answer: answer, Comment: comment,
		})
	} else {
		_, err = q.AnswerOccurrence(ctx, &repository.AnswerOccurrenceParams{
			Workspace: workspace, Event: series.ID, UserID: actor.User, Occurrence: *occurrence, Answer: answer,
			Comment: comment,
		})
	}
	if err != nil {
		return Event{}, i.dbErr("answer an event", err)
	}
	if err = i.notifyAnswer(ctx, o.tx, series, occurrence, answer, actor); err != nil {
		return Event{}, err
	}
	if err = i.publish(ctx, o.tx, workspace, series.Calendar, EventEventAnswered, &series.ID); err != nil {
		return Event{}, err
	}
	if err = i.commit(ctx, o); err != nil {
		return Event{}, err
	}
	InvitationsAnsweredTotal.Inc(string(answer))
	return i.Event(ctx, workspace, series.ID, actor)
}

// Invitations returns the occurrences in [from, to) of the events the
// actor is invited to, by start, at most [MaxOccurrences], each with their
// answer to it: only those answered one of `answers` when any are given.
// Cancelled events are left out; those the actor removed from their
// calendar are declined ones. Attendees read the whole event.
func (i *Instance) Invitations(
	ctx context.Context,
	workspace types.IDV7,
	from, to time.Time,
	answers []repository.CalendarAnswer,
	actor Actor,
) ([]Occurrence, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, err
	}
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	for _, a := range answers {
		if !a.Valid() {
			return nil, ErrInvalidAnswer
		}
	}
	q := i.db.Read().GetRepository()
	events, ids, err := i.invitedEvents(ctx, q, workspace, actor.User, from, to, true, nil)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	attendees, occurrenceAnswers, err := i.attendees(ctx, q, workspace, ids)
	if err != nil {
		return nil, err
	}
	occurrences, err := Occurrences(events, from, to, MaxOccurrences)
	if err != nil {
		return nil, err
	}
	out := withAnswers(occurrences, actor.User, actor.User, attendees, occurrenceAnswers)
	if err = i.withExternal(ctx, q, workspace, out, func(Occurrence) bool { return true }); err != nil {
		return nil, err
	}
	if len(answers) == 0 {
		return out, nil
	}
	return slices.DeleteFunc(out, func(o Occurrence) bool { return !slices.Contains(answers, o.Answer) }), nil
}

// RemoveInvitation takes an event the actor is invited to out of their
// calendar: it declines it, and the organizer is notified so.
func (i *Instance) RemoveInvitation(ctx context.Context, workspace, id types.IDV7, actor Actor) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	o, err := i.begin(ctx)
	if err != nil {
		return err
	}
	defer i.rollback(ctx, o)
	q := o.q

	series, _, err := i.invitedTo(ctx, q, workspace, id, nil, actor)
	if err != nil {
		return err
	}
	if _, err = q.RemoveInvitation(ctx, &repository.RemoveInvitationParams{
		Workspace: workspace, Event: series.ID, UserID: actor.User,
	}); err != nil {
		return i.dbErr("remove an invitation", err)
	}
	if err = i.notifyAnswer(ctx, o.tx, series, nil, repository.CalendarAnswerDeclined, actor); err != nil {
		return err
	}
	if err = i.publish(ctx, o.tx, workspace, series.Calendar, EventEventAnswered, &series.ID); err != nil {
		return err
	}
	return i.commit(ctx, o)
}

// invitedTo loads the event (the series, for an occurrence changed on its
// own) the actor is invited to, and the occurrence answered if any.
func (i *Instance) invitedTo(
	ctx context.Context,
	q repository.Querier,
	workspace, id types.IDV7,
	occurrence *time.Time,
	actor Actor,
) (Event, *time.Time, error) {
	row, err := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return Event{}, nil, ErrNoSuchEvent
	}
	if err != nil {
		return Event{}, nil, i.dbErr("load an event", err)
	}
	if row.Parent.Valid {
		occurrence = db.ToTimePTR(row.RecurrenceID)
		if row, err = q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{
			Workspace: workspace, ID: row.Parent.IDV7,
		}); err != nil {
			return Event{}, nil, i.dbErr("load a series", err)
		}
	}
	invited, err := q.IsEventAttendee(ctx, &repository.IsEventAttendeeParams{
		Workspace: workspace, Event: row.ID, UserID: actor.User,
	})
	if err != nil {
		return Event{}, nil, i.dbErr("check an invitation", err)
	}
	if !invited {
		return Event{}, nil, ErrNotInvited
	}
	e := eventFromDB(row)
	if occurrence == nil {
		return e, nil, nil
	}
	at := occurrence.Truncate(time.Second).UTC()
	if e.Recurrence == "" {
		return Event{}, nil, ErrInvalidOccurrence
	}
	rule, err := ParseRecurrence(e.Recurrence, e.Start, e.TimeZone)
	if err != nil {
		return Event{}, nil, err
	}
	if !isOccurrence(rule, at) && !row.Parent.Valid {
		if _, overErr := q.SelectCalendarEventOverride(ctx, &repository.SelectCalendarEventOverrideParams{
			Workspace: workspace, Parent: e.ID, RecurrenceID: at,
		}); overErr != nil {
			return Event{}, nil, ErrInvalidOccurrence
		}
	}
	return e, &at, nil
}

// checkAttendees checks who an organizer invites: active members of the
// workspace, at most [MaxAttendees] and one bot that joins calls
// ([ErrTooManyBots]), the organizer left out. Returns how many are people.
func (i *Instance) checkAttendees(
	ctx context.Context,
	workspace, organizer types.IDV7,
	list []types.IDV7,
) ([]types.IDV7, int, error) {
	out := make([]types.IDV7, 0, len(list))
	for _, u := range list {
		if u != organizer && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	if len(out) > MaxAttendees+1 {
		return nil, 0, ErrInvalidAttendees
	}
	if len(out) == 0 {
		return out, 0, nil
	}
	members, err := i.workspaces.ActiveMembersIn(ctx, workspace, out)
	if err != nil {
		return nil, 0, err
	}
	if len(members) != len(out) {
		return nil, 0, ErrInvalidAttendees
	}
	people, bots, err := i.splitBots(ctx, nil, workspace, out)
	switch {
	case err != nil:
		return nil, 0, err
	case len(bots) > 1:
		return nil, 0, ErrTooManyBots
	case len(people) > MaxAttendees:
		return nil, 0, ErrInvalidAttendees
	}
	return out, len(people), nil
}

// setAttendees makes `list` the attendees of an event; returns who was
// added and who was taken off.
func (i *Instance) setAttendees(
	ctx context.Context,
	o *op,
	e Event,
	list []types.IDV7,
) ([]types.IDV7, []types.IDV7, error) {
	q := o.q
	before, _, err := i.attendees(ctx, q, e.Workspace, []types.IDV7{e.ID})
	if err != nil {
		return nil, nil, err
	}
	removed, err := q.DeleteEventAttendeesNotIn(ctx, &repository.DeleteEventAttendeesNotInParams{
		Workspace: e.Workspace, Event: e.ID, Users: list,
	})
	if err != nil {
		return nil, nil, i.dbErr("take attendees off", err)
	}
	if err = q.InsertEventAttendees(ctx, &repository.InsertEventAttendeesParams{
		Workspace: e.Workspace, Event: e.ID, Users: list,
	}); err != nil {
		return nil, nil, i.dbErr("invite attendees", err)
	}
	if err = i.acceptForBots(ctx, o, e.Workspace, e.ID, list); err != nil {
		return nil, nil, err
	}
	var added []types.IDV7
	for _, u := range list {
		if !slices.ContainsFunc(before[e.ID], func(a Attendee) bool { return a.User == u }) {
			added = append(added, u)
		}
	}
	return added, unique(removed), nil
}

// attendees loads the attendees of events, and their answers to single
// occurrences.
func (i *Instance) attendees(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	events []types.IDV7,
) (map[types.IDV7][]Attendee, map[types.IDV7][]OccurrenceAnswer, error) {
	rows, err := q.SelectEventAttendees(ctx, &repository.SelectEventAttendeesParams{
		Workspace: workspace, Events: events,
	})
	if err != nil {
		return nil, nil, i.dbErr("list attendees", err)
	}
	attendees := map[types.IDV7][]Attendee{}
	answers := map[types.IDV7][]OccurrenceAnswer{}
	for _, r := range rows {
		if r.Occurrence.Valid {
			answers[r.Event] = append(answers[r.Event], OccurrenceAnswer{
				User: r.User, Occurrence: r.Occurrence.Time.UTC(), Answer: r.Answer, Comment: r.Comment,
				AnsweredAt: db.ToTimePTR(r.AnsweredAt),
			})
			continue
		}
		attendees[r.Event] = append(attendees[r.Event], Attendee{
			User: r.User, Answer: r.Answer, Comment: r.Comment, AnsweredAt: db.ToTimePTR(r.AnsweredAt),
			Hidden: r.Hidden,
		})
	}
	return attendees, answers, nil
}

// invitations are the occurrences in [from, to) of the events a member is
// invited to, in their calendar `calendar`, with their answers: busy when
// accepted or tentative. Others than the member see busy slots only.
func (i *Instance) invitations(
	ctx context.Context,
	q repository.Querier,
	c Calendar,
	from, to time.Time,
	reader types.IDV7,
) ([]Occurrence, error) {
	if c.Kind != repository.CalendarKindPersonal || !c.Default || c.Owner == nil {
		return nil, nil
	}
	user := *c.Owner
	events, ids, err := i.invitedEvents(ctx, q, c.Workspace, user, from, to, false, &c.ID)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	attendees, answers, err := i.attendees(ctx, q, c.Workspace, ids)
	if err != nil {
		return nil, err
	}
	occurrences, err := Occurrences(events, from, to, MaxOccurrences)
	if err != nil {
		return nil, err
	}
	return withAnswers(occurrences, user, reader, attendees, answers), nil
}

// invitedEvents are the events and series `user` is invited to that may
// have an occurrence in [from, to) (all-day slack included), but the
// cancelled ones, those they removed unless `withRemoved`, and those of
// the calendar `except`; with their changed occurrences, and the ids of
// the events and series.
func (i *Instance) invitedEvents(
	ctx context.Context,
	q repository.Querier,
	workspace, user types.IDV7,
	from, to time.Time,
	withRemoved bool,
	except *types.IDV7,
) ([]Event, []types.IDV7, error) {
	rows, err := q.SelectInvitationsInRange(ctx, &repository.SelectInvitationsInRangeParams{
		Workspace: workspace, UserID: user, WithRemoved: withRemoved, RangeFrom: from.Add(-allDaySlack),
		RangeTo: to.Add(allDaySlack), MaxRows: maxRangeRows,
	})
	if err != nil {
		return nil, nil, i.dbErr("list invitations", err)
	}
	ids := make([]types.IDV7, 0, len(rows))
	events := make([]Event, 0, len(rows))
	for _, r := range rows {
		if except == nil || r.Calendar != *except {
			ids = append(ids, r.ID)
			events = append(events, eventFromDB(r))
		}
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	overrides, err := q.SelectEventOverridesOf(ctx, &repository.SelectEventOverridesOfParams{
		Workspace: workspace, Parents: ids,
	})
	if err != nil {
		return nil, nil, i.dbErr("list changed occurrences", err)
	}
	for _, r := range overrides {
		events = append(events, eventFromDB(r))
	}
	return events, ids, nil
}

// withAnswers marks occurrences as invitations of `user`, with their
// answers: busy when accepted or tentative. A reader other than them sees
// busy slots only.
func withAnswers(
	occurrences []Occurrence,
	user, reader types.IDV7,
	attendees map[types.IDV7][]Attendee,
	answers map[types.IDV7][]OccurrenceAnswer,
) []Occurrence {
	out := make([]Occurrence, 0, len(occurrences))
	for _, o := range occurrences {
		series := o.Event
		if o.Series != nil {
			series = *o.Series
		}
		o.Invitation = true
		o.Answer = answerOf(user, attendees[series], answers[series], o.RecurrenceID)
		o.Busy = o.Busy && (o.Answer == repository.CalendarAnswerAccepted ||
			o.Answer == repository.CalendarAnswerTentative)
		if reader != user {
			if !o.Busy || o.Status == repository.CalendarEventStatusCancelled {
				continue
			}
			o.Details = nil
		}
		out = append(out, o)
	}
	return out
}

// before is what a change applies to, as it was: the event, or the
// occurrence.
func (t target) before() Event {
	e := t.event
	if t.scope != ScopeOne {
		return e
	}
	if t.override != nil {
		return *t.override
	}
	e.Start, e.End = *t.occurrence, t.occurrence.Add(e.End.Sub(e.Start))
	return e
}

// change is what a change of an event did.
type change struct {
	// event is the event, the occurrence or the new series changed.
	event Event
	kind  mails.CalendarMailKind
	// timing tells its time changed.
	timing bool
	// tellExternal tells something people invited by email know changed.
	tellExternal bool
}

// afterUpdate applies a change of an event to its invitations: attendees
// asked again when its time changed (for the occurrence changed, or the
// new series), the list replaced, and the mails. Returns who is invited.
func (i *Instance) afterUpdate(
	ctx context.Context,
	o *op,
	t target,
	changed Event,
	params UpdateEventParams,
	actor Actor,
) ([]types.IDV7, error) {
	q, before := o.q, t.event
	invites, err := i.checkSize(ctx, o, before, params, actor)
	if err != nil {
		return nil, err
	}
	attendees, _, err := i.attendees(ctx, q, before.Workspace, []types.IDV7{before.ID})
	if err != nil {
		return nil, err
	}
	invited := invitees(attendees[before.ID], actor.User)
	ref := t.before()
	timing := !changed.Start.Equal(ref.Start) || !changed.End.Equal(ref.End) || changed.AllDay != ref.AllDay ||
		changed.Recurrence != ref.Recurrence && t.scope != ScopeOne || changed.TimeZone != ref.TimeZone
	if err = i.askAgain(ctx, q, t, changed, timing, actor); err != nil {
		return nil, err
	}
	if err = i.acceptForBots(ctx, o, before.Workspace, t.asked(changed), invited); err != nil {
		return nil, err
	}
	var added []types.IDV7
	if params.Attendees != nil {
		if invited, added, err = i.replaceAttendees(ctx, o, changed, invited, *params.Attendees, actor); err != nil {
			return nil, err
		}
	}
	kind := mails.CalendarUpdated
	shared := timing || changed.Title != ref.Title || changed.Location != ref.Location || changed.Status != ref.Status
	if changed.Status == repository.CalendarEventStatusCancelled && ref.Status != changed.Status {
		kind = mails.CalendarCancelled
	}
	if shared || changed.Description != ref.Description {
		if err = i.notify(ctx, o, changed, kind, invited, nil, timing && kind == mails.CalendarUpdated); err != nil {
			return nil, err
		}
	}
	external, err := i.updateExternal(ctx, o, t, change{
		event: changed, kind: kind, timing: timing, tellExternal: shared,
	}, invites, actor)
	if err != nil {
		return nil, err
	}
	o.after = append(o.after, func() { InvitationsSentTotal.Add(float64(len(added) + len(external))) })
	return append(invited, added...), nil
}

// checkInvited checks who a new event invites: members, and the others by
// email, at most [MaxAttendees] together.
func (i *Instance) checkInvited(
	ctx context.Context,
	workspace types.IDV7,
	params EventParams,
	actor Actor,
) ([]types.IDV7, []ExternalInvite, error) {
	invited, people, err := i.checkAttendees(ctx, workspace, actor.User, params.Attendees)
	if err != nil {
		return nil, nil, err
	}
	external, err := cleanInvites(params.External)
	if err != nil {
		return nil, nil, err
	}
	if people+len(external) > MaxAttendees {
		return nil, nil, ErrInvalidAttendees
	}
	if err = checkCallChoices(slicesteroid.Map(external, func(in ExternalInvite) *bool {
		return in.CanJoinCall
	})); err != nil {
		return nil, nil, err
	}
	if err = i.checkInvites(ctx, workspace, external); err != nil {
		return nil, nil, err
	}
	return invited, external, nil
}

// checkSize reads who a change invites by email, nil when it
// leaves them, and checks an event whose lists change has at most
// [MaxAttendees] people, members and external ones together.
func (i *Instance) checkSize(
	ctx context.Context,
	o *op,
	e Event,
	params UpdateEventParams,
	actor Actor,
) (*[]ExternalInvite, error) {
	if params.Attendees == nil && params.External == nil {
		return nil, nil
	}
	if err := i.loadInvited(ctx, o.q, &e); err != nil {
		return nil, err
	}
	members, external := slicesteroid.Map(e.Attendees, func(a Attendee) types.IDV7 { return a.User }), len(e.External)
	if params.Attendees != nil {
		members = slices.DeleteFunc(unique(*params.Attendees), func(u types.IDV7) bool { return u == actor.User })
	}
	var invites *[]ExternalInvite
	if params.External != nil {
		list, err := cleanInvites(*params.External)
		if err != nil {
			return nil, err
		}
		invites, external = &list, len(list)
	}
	people, _, err := i.splitBots(ctx, o, e.Workspace, members)
	if err != nil {
		return nil, err
	}
	if len(people)+external > MaxAttendees {
		return nil, ErrInvalidAttendees
	}
	return invites, nil
}

// askAgain checks new times against the working hours, and clears the
// answers they make stale: to the whole event, or to the occurrence
// changed; a new series takes the attendees, asked again or not.
func (i *Instance) askAgain(
	ctx context.Context,
	q repository.Querier,
	t target,
	changed Event,
	timing bool,
	actor Actor,
) error {
	if timing {
		if err := i.workHours.CheckEvent(ctx, changed.Workspace, actor.User, changed.Start, changed.End,
			changed.AllDay); err != nil {
			return err
		}
	}
	before := t.event
	var err error
	switch {
	case t.scope == ScopeOne && timing:
		err = q.ResetOccurrenceAnswers(ctx, &repository.ResetOccurrenceAnswersParams{
			Workspace: before.Workspace, Event: before.ID, Occurrence: *t.occurrence,
		})
	case t.scope == ScopeFollowing && changed.ID != before.ID:
		err = q.CopyEventAttendees(ctx, &repository.CopyEventAttendeesParams{
			Workspace: before.Workspace, FromEvent: before.ID, ToEvent: changed.ID, Reset: timing,
		})
	case timing:
		err = q.ResetEventAnswers(
			ctx,
			&repository.ResetEventAnswersParams{Workspace: before.Workspace, Event: before.ID},
		)
	}
	if err != nil {
		return i.dbErr("ask attendees again", err)
	}
	return nil
}

// asked is the event whose attendees [Instance.askAgain] asks again.
func (t target) asked(changed Event) types.IDV7 {
	if t.scope == ScopeOne {
		return t.event.ID
	}
	return changed.ID
}

// replaceAttendees makes `list` the attendees of an event, by its
// organizer, and mails who is invited and who is no longer. Returns who
// was invited before and still is, and who was added.
func (i *Instance) replaceAttendees(
	ctx context.Context,
	o *op,
	e Event,
	before, list []types.IDV7,
	actor Actor,
) ([]types.IDV7, []types.IDV7, error) {
	list, _, err := i.checkAttendees(ctx, e.Workspace, actor.User, list)
	if err != nil {
		return nil, nil, err
	}
	added, removed, err := i.setAttendees(ctx, o, e, list)
	if err != nil {
		return nil, nil, err
	}
	if err = i.notify(ctx, o, e, mails.CalendarInvited, added, nil, false); err != nil {
		return nil, nil, err
	}
	if err = i.notifyInvited(ctx, o, e, added, actor); err != nil {
		return nil, nil, err
	}
	if err = i.notify(ctx, o, e, mails.CalendarCancelled, removed, nil, false); err != nil {
		return nil, nil, err
	}
	kept := make([]types.IDV7, 0, len(before))
	for _, u := range before {
		if slices.Contains(list, u) && !slices.Contains(added, u) {
			kept = append(kept, u)
		}
	}
	return kept, added, nil
}

// invitees are the attendees who still show an event, but `except`.
func invitees(list []Attendee, except types.IDV7) []types.IDV7 {
	out := make([]types.IDV7, 0, len(list))
	for _, a := range list {
		if !a.Hidden && a.User != except {
			out = append(out, a.User)
		}
	}
	return out
}

// unique drops repeated users (an attendee and their occurrence answers).
func unique(list []types.IDV7) []types.IDV7 {
	out := make([]types.IDV7, 0, len(list))
	for _, u := range list {
		if !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// answerOf is a user's answer to an occurrence: theirs to it, else theirs
// to the whole event.
func answerOf(
	user types.IDV7,
	attendees []Attendee,
	answers []OccurrenceAnswer,
	occurrence *time.Time,
) repository.CalendarAnswer {
	if occurrence != nil {
		for _, a := range answers {
			if a.User == user && a.Occurrence.Equal(*occurrence) {
				return a.Answer
			}
		}
	}
	for _, a := range attendees {
		if a.User == user {
			return a.Answer
		}
	}
	return repository.CalendarAnswerNeedsAction
}

// notify mails attendees, but the bots that join calls, about an event (or its occurrence at
// `occurrence`), in the transaction of the change, when mailing is on.
func (i *Instance) notify(
	ctx context.Context,
	o *op,
	e Event,
	kind mails.CalendarMailKind,
	to []types.IDV7,
	occurrence *time.Time,
	answerAgain bool,
) error {
	if len(to) == 0 || !i.mailing.Enabled(ctx) {
		return nil
	}
	to, _, err := i.splitBots(ctx, o, e.Workspace, to)
	if err != nil || len(to) == 0 {
		return err
	}
	tx := o.tx
	w, err := i.workspaces.Get(ctx, e.Workspace, tx)
	if err != nil {
		return fmt.Errorf("failed to load the workspace: %w", err)
	}
	info := mails.CalendarMailEvent{
		ID: e.ID, Title: e.Title, When: when(e, occurrence), Location: e.Location,
		Repeats: e.Recurrence != "" && occurrence == nil, AnswerAgain: answerAgain,
	}
	if e.CreatedBy != nil {
		info.Organizer = i.displayName(ctx, tx, w, *e.CreatedBy)
	}
	for _, id := range to {
		u, getErr := i.users.Get(ctx, id, tx)
		if getErr != nil {
			i.logger.Warn("failed to load an attendee to mail", zap.Error(getErr))
			continue
		}
		calendar, calErr := i.db.Write().GetRepository().WithTx(tx).DefaultCalendarID(ctx,
			&repository.DefaultCalendarIDParams{Workspace: e.Workspace, Owner: id})
		if calErr != nil {
			return i.dbErr("find a default calendar", calErr)
		}
		info.Calendar = calendar
		msg, mailErr := mails.CalendarEvent(ctx, u, w, kind, info)
		if mailErr != nil {
			return mailErr
		}
		if _, err = i.mailing.NewMail(ctx, msg, tx); err != nil {
			return fmt.Errorf("failed to queue a calendar mail: %w", err)
		}
	}
	return nil
}

// displayName names a user in a workspace: nickname (when the workspace
// uses them), else first and last names, else their email.
func (i *Instance) displayName(ctx context.Context, tx pgx.Tx, w workspaces.Workspace, id types.IDV7) string {
	u, err := i.users.Get(ctx, id, tx)
	if err != nil {
		return "?"
	}
	n, err := u.GetNames(ctx, w.NullID(), tx)
	if err != nil {
		return u.Email()
	}
	return n.DisplayName(u.Email(), i.useNicknames(ctx, w.ID()))
}

// useNicknames tells whether a workspace uses nicknames; true when it
// cannot be read, as by default.
func (i *Instance) useNicknames(ctx context.Context, workspace types.IDV7) bool {
	used, err := i.workspaceSettings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		i.logger.Warn("failed to read whether the workspace uses nicknames", zap.Error(err))
		return true
	}
	return used
}

// when is when an event, or its occurrence, takes place: dates for an
// all-day event, times in the event's time zone otherwise.
func when(e Event, occurrence *time.Time) string {
	start := e.Start
	if occurrence != nil {
		start = *occurrence
	}
	end := start.Add(e.End.Sub(e.Start))
	if e.AllDay {
		last := end.AddDate(0, 0, -1)
		if last.After(start) {
			return start.Format(time.DateOnly) + " – " + last.Format(time.DateOnly)
		}
		return start.Format(time.DateOnly)
	}
	loc, err := time.LoadLocation(e.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	start, end = start.In(loc), end.In(loc)
	out := start.Format("2006-01-02 15:04")
	if end.After(start) {
		if end.Format(time.DateOnly) == start.Format(time.DateOnly) {
			out += " – " + end.Format("15:04")
		} else {
			out += " – " + end.Format("2006-01-02 15:04")
		}
	}
	return out + " (" + e.TimeZone + ")"
}
