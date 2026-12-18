package calendars

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchLink is returned for an unknown answer link.
	ErrNoSuchLink = errors.New("no such answer link")
	// ErrLinkUnavailable is returned for an answer link of a workspace that
	// is locked, or whose calendars are off.
	ErrLinkUnavailable = errors.New("answer link is unavailable")
	// ErrEventChanged is returned when answering an event that changed
	// since it was read.
	ErrEventChanged = errors.New("event changed since it was read")
	// ErrNotAnswerable is returned when answering by link an event that is
	// cancelled or over, or in a read-only workspace.
	ErrNotAnswerable = errors.New("event does not take answers")
)

// ExternalAttendee is someone invited to an event by email, without an
// account in the workspace, and their one answer to all of it.
type ExternalAttendee struct {
	ID         types.IDV7
	Email      string
	Answer     repository.CalendarAnswer
	Comment    string
	AnsweredAt *time.Time
	// AskedAgain tells their answer was cleared by a change of the
	// event's time.
	AskedAgain bool
	// CanJoinCall is the organizer's choice of whether they may join the
	// call of the event; nil without one ([Event.CallJoiners]).
	CanJoinCall *bool
}

// ExternalInvite is someone an organizer invites by email.
type ExternalInvite struct {
	Email string
	// CanJoinCall lets them join the call of the event, or not; nil to
	// choose nothing, or leave it as it is.
	CanJoinCall *bool
}

// LinkState is what an answer link shows.
type LinkState string

// The states of an answer link.
const (
	// LinkActive takes an answer.
	LinkActive LinkState = "active"
	// LinkChanged takes an answer again: the time changed since the last
	// one.
	LinkChanged LinkState = "changed"
	// LinkCancelled is an event cancelled or deleted, or an invitation
	// withdrawn.
	LinkCancelled LinkState = "cancelled"
	// LinkPassed is an event that is over.
	LinkPassed LinkState = "passed"
	// LinkReadOnly is an event of a read-only workspace.
	LinkReadOnly LinkState = "read_only"
)

// LinkedEvent is what an answer link shows to the person invited: never
// the description, nor who else is invited.
type LinkedEvent struct {
	State LinkState
	// Event is nil once it is deleted or the invitation withdrawn; only
	// its Title is then known.
	Event     *Event
	Title     string
	Workspace string
	Organizer string
	Attendee  ExternalAttendee
}

// EventByLink returns the event of an answer link, for who holds it.
// Reading it answers nothing. [ErrNoSuchLink] for an unknown link,
// [ErrLinkUnavailable] when the workspace does not serve it.
func (i *Instance) EventByLink(ctx context.Context, token string) (LinkedEvent, error) {
	q := i.db.Read().GetRepository()
	a, w, err := i.linkedAttendee(ctx, q, token)
	if err != nil {
		return LinkedEvent{}, err
	}
	var e *Event
	if a.Event.Valid {
		row, selErr := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{
			Workspace: a.Workspace, ID: a.Event.IDV7,
		})
		if selErr != nil && !db.IsErrNotFound(selErr) {
			return LinkedEvent{}, i.dbErr("load an event", selErr)
		}
		if selErr == nil {
			e = new(eventFromDB(row))
		}
	}
	return i.linkedEvent(ctx, nil, w, e, a), nil
}

// AnswerByLink records the answer of who holds an answer link, to all of
// the event, as they read it: [ErrEventChanged] when its `revision` is no
// longer the one given. [ErrNotAnswerable] when it takes no answer.
func (i *Instance) AnswerByLink(
	ctx context.Context,
	token string,
	answer repository.CalendarAnswer,
	comment string,
	revision int32,
) (LinkedEvent, error) {
	if answer == repository.CalendarAnswerNeedsAction || !answer.Valid() ||
		utf8.RuneCountInString(comment) > MaxAnswerCommentLength {
		return LinkedEvent{}, ErrInvalidAnswer
	}
	o, err := i.begin(ctx)
	if err != nil {
		return LinkedEvent{}, err
	}
	defer i.rollback(ctx, o)

	a, w, err := i.linkedAttendee(ctx, o.q, token)
	if err != nil {
		return LinkedEvent{}, err
	}
	if !a.Event.Valid {
		return LinkedEvent{}, ErrNotAnswerable
	}
	row, err := o.q.SelectCalendarEventForUpdate(ctx, &repository.SelectCalendarEventForUpdateParams{
		Workspace: a.Workspace, ID: a.Event.IDV7,
	})
	if db.IsErrNotFound(err) {
		return LinkedEvent{}, ErrNotAnswerable
	}
	if err != nil {
		return LinkedEvent{}, i.dbErr("lock an event", err)
	}
	e := eventFromDB(row)
	if s := linkState(w, &e, a, time.Now()); s != LinkActive && s != LinkChanged {
		return LinkedEvent{}, ErrNotAnswerable
	}
	if e.Revision != revision {
		return LinkedEvent{}, ErrEventChanged
	}
	a, err = o.q.AnswerExternalAttendee(ctx, &repository.AnswerExternalAttendeeParams{
		Workspace: a.Workspace, ID: a.ID, Answer: answer, Comment: comment,
	})
	if db.IsErrNotFound(err) {
		return LinkedEvent{}, ErrNotAnswerable
	}
	if err != nil {
		return LinkedEvent{}, i.dbErr("answer an event by link", err)
	}
	if err = i.notifyExternalAnswer(ctx, o.tx, e, a); err != nil {
		return LinkedEvent{}, err
	}
	if err = i.publish(ctx, o.tx, e.Workspace, e.Calendar, EventEventAnswered, &e.ID); err != nil {
		return LinkedEvent{}, err
	}
	out := i.linkedEvent(ctx, o.tx, w, &e, a)
	if err = i.commit(ctx, o); err != nil {
		return LinkedEvent{}, err
	}
	InvitationsAnsweredTotal.Inc(string(answer))
	return out, nil
}

// linkedAttendee is who holds an answer link, and their workspace, checked
// to serve it.
func (i *Instance) linkedAttendee(
	ctx context.Context,
	q repository.Querier,
	token string,
) (*repository.CalendarsExternalAttendee, workspaces.Workspace, error) {
	a, err := q.SelectExternalAttendeeByLink(ctx, hashFeedToken(token))
	if db.IsErrNotFound(err) {
		return nil, nil, ErrNoSuchLink
	}
	if err != nil {
		return nil, nil, i.dbErr("find an answer link", err)
	}
	w, err := i.workspaces.Get(ctx, a.Workspace)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return nil, nil, ErrNoSuchLink
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read the workspace: %w", err)
	}
	if w.State() == repository.WorkspaceStateLocked {
		return nil, nil, ErrLinkUnavailable
	}
	if err = i.requireEnabled(ctx, a.Workspace); errors.Is(err, ErrDisabled) {
		return nil, nil, ErrLinkUnavailable
	} else if err != nil {
		return nil, nil, err
	}
	return a, w, nil
}

// linkedEvent is what an answer link shows; `e` is nil when it is gone.
func (i *Instance) linkedEvent(
	ctx context.Context,
	tx pgx.Tx,
	w workspaces.Workspace,
	e *Event,
	a *repository.CalendarsExternalAttendee,
) LinkedEvent {
	out := LinkedEvent{
		State: linkState(w, e, a, time.Now()), Event: e, Title: a.Title, Workspace: w.Name(),
		Attendee: externalFromDB(a),
	}
	if e != nil {
		out.Title = e.Title
		if e.CreatedBy != nil {
			out.Organizer, _ = i.organizerOf(ctx, tx, w, e)
		}
	}
	return out
}

// organizerOf names the organizer of an event for people outside the
// workspace, never by their email: by the workspace when they have no
// name. Returns their language too.
func (i *Instance) organizerOf(
	ctx context.Context,
	tx pgx.Tx,
	w workspaces.Workspace,
	e *Event,
) (string, i18n.Locale) {
	if e.CreatedBy == nil {
		return w.Name(), i18n.DefaultLocale
	}
	var txs []pgx.Tx
	if tx != nil {
		txs = append(txs, tx)
	}
	u, err := i.users.Get(ctx, *e.CreatedBy, txs...)
	if err != nil {
		return w.Name(), i18n.DefaultLocale
	}
	n, err := u.GetNames(ctx, w.NullID(), txs...)
	if err != nil {
		return w.Name(), u.Locale()
	}
	if name := n.DisplayName("", i.useNicknames(ctx, w.ID())); name != "" {
		return name, u.Locale()
	}
	return w.Name(), u.Locale()
}

// external loads the people invited to events by email.
func (i *Instance) external(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	events []types.IDV7,
) (map[types.IDV7][]ExternalAttendee, error) {
	out := map[types.IDV7][]ExternalAttendee{}
	if len(events) == 0 {
		return out, nil
	}
	rows, err := q.SelectExternalAttendees(ctx, &repository.SelectExternalAttendeesParams{
		Workspace: workspace, Events: events,
	})
	if err != nil {
		return nil, i.dbErr("list external attendees", err)
	}
	for _, r := range rows {
		out[r.Event.IDV7] = append(out[r.Event.IDV7], externalFromDB(r))
	}
	return out, nil
}

// withExternal gives occurrences the people invited by email to their
// events, for a reader who sees the attendees of those `sees` tells.
func (i *Instance) withExternal(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	occurrences []Occurrence,
	sees func(Occurrence) bool,
) error {
	seriesOf := func(o Occurrence) types.IDV7 {
		if o.Series != nil {
			return *o.Series
		}
		return o.Event
	}
	var ids []types.IDV7
	known := map[types.IDV7]bool{}
	for _, o := range occurrences {
		if id := seriesOf(o); o.Details != nil && !known[id] && sees(o) {
			known[id] = true
			ids = append(ids, id)
		}
	}
	external, err := i.external(ctx, q, workspace, ids)
	if err != nil {
		return err
	}
	for n, o := range occurrences {
		if list := external[seriesOf(o)]; o.Details != nil && len(list) > 0 {
			details := *o.Details
			details.External = list
			occurrences[n].Details = &details
		}
	}
	return nil
}

// cleanInvites reads the people an organizer invites, once each, with the
// last choice given: [guests.AddressesError] names the malformed addresses.
func cleanInvites(list []ExternalInvite) ([]ExternalInvite, error) {
	addresses, err := guests.CleanAddresses(addressesOf(list))
	if err != nil {
		return nil, err
	}
	out := slicesteroid.Map(addresses, func(a string) ExternalInvite { return ExternalInvite{Email: a} })
	for _, in := range list {
		address, _ := guests.CleanAddress(in.Email)
		if n := slices.Index(addresses, address); n >= 0 && in.CanJoinCall != nil {
			out[n].CanJoinCall = in.CanJoinCall
		}
	}
	return out, nil
}

func addressesOf(list []ExternalInvite) []string {
	return slicesteroid.Map(list, func(in ExternalInvite) string { return in.Email })
}

// checkInvites checks people may be invited by email: mailing is on
// ([guests.ErrNoMailing]), and none is a member ([guests.MembersError]).
func (i *Instance) checkInvites(ctx context.Context, workspace types.IDV7, list []ExternalInvite) error {
	if len(list) == 0 {
		return nil
	}
	addresses := addressesOf(list)
	if !i.mailing.Enabled(ctx) {
		return guests.ErrNoMailing
	}
	members, err := i.workspaces.ActiveMembersByEmail(ctx, workspace, addresses)
	if err != nil {
		return err
	}
	var refused []string
	for _, a := range addresses {
		if _, ok := members[a]; ok {
			refused = append(refused, a)
		}
	}
	if len(refused) > 0 {
		return &guests.MembersError{Addresses: refused}
	}
	return nil
}

// inviteExternal invites people to an event by email, checked by
// [Instance.checkInvites], within the sending limits. The caller mails them
// ([Instance.mailInvited]).
func (i *Instance) inviteExternal(
	ctx context.Context,
	o *op,
	e Event,
	list []ExternalInvite,
	actor Actor,
) ([]ExternalAttendee, error) {
	if len(list) == 0 {
		return nil, nil
	}
	if err := i.guests.CountInvitations(ctx, o.tx, e.Workspace, actor.User, len(list)); err != nil {
		return nil, err
	}
	out := make([]ExternalAttendee, 0, len(list))
	for _, in := range list {
		row, err := o.q.InsertExternalAttendee(ctx, &repository.InsertExternalAttendeeParams{
			Workspace: e.Workspace, Event: e.ID, Email: in.Email, Title: e.Title,
			Answer: repository.CalendarAnswerNeedsAction, CanJoinCall: db.FromBoolPTR(in.CanJoinCall),
		})
		if err != nil {
			return nil, i.dbErr("invite someone by email", err)
		}
		out = append(out, externalFromDB(row))
	}
	return out, nil
}

// mailInvited mails people invited to an event by email, with the link to
// its call of those `tokens` has.
func (i *Instance) mailInvited(
	ctx context.Context,
	o *op,
	e Event,
	people []ExternalAttendee,
	tokens map[string]string,
) error {
	return i.mailExternal(ctx, o, externalMail{
		kind: mails.CalendarInvited, about: e, series: []types.IDV7{e.ID}, callTokens: tokens,
	}, people)
}

// welcomeExternal mails the people invited to a new event by email, with
// the link to its call for those who may join it.
func (i *Instance) welcomeExternal(ctx context.Context, o *op, e Event) error {
	if len(e.External) == 0 {
		return nil
	}
	var tokens map[string]string
	if e.CallEnabled {
		var err error
		if tokens, err = i.syncCallGuests(ctx, o, e.Workspace, e.ID, true); err != nil {
			return err
		}
	}
	return i.mailInvited(ctx, o, e, e.External, tokens)
}

// uninviteExternal tells the people invited to an event by email it is
// deleted, or some of its occurrences, `gone` telling nothing is left of it.
func (i *Instance) uninviteExternal(
	ctx context.Context,
	o *op,
	e Event,
	gone bool,
	occurrence *time.Time,
	people []ExternalAttendee,
) error {
	if e.CallEnabled && len(people) > 0 {
		if _, err := i.syncCallGuests(ctx, o, e.Workspace, e.ID, false); err != nil {
			return err
		}
	}
	if gone {
		return i.cancelExternal(ctx, o, e, e.Revision+1, occurrence, people)
	}
	return i.mailExternal(ctx, o, externalMail{
		kind: mails.CalendarCancelled, about: e, occurrence: occurrence, series: []types.IDV7{e.ID},
	}, people)
}

// replaceExternal makes `list` who is invited by email to an event:
// mails who is no longer, and invites the new ones, for the caller to mail
// ([Instance.mailInvited]). Returns who still is, and who was added.
func (i *Instance) replaceExternal(
	ctx context.Context,
	o *op,
	e Event,
	before []ExternalAttendee,
	list []ExternalInvite,
	actor Actor,
) ([]ExternalAttendee, []ExternalAttendee, error) {
	addresses := addressesOf(list)
	var kept, removed []ExternalAttendee
	for _, a := range before {
		if slices.Contains(addresses, a.Email) {
			kept = append(kept, a)
		} else {
			removed = append(removed, a)
		}
	}
	added := slices.DeleteFunc(slices.Clone(list), func(in ExternalInvite) bool {
		return slices.ContainsFunc(before, func(a ExternalAttendee) bool { return a.Email == in.Email })
	})
	if err := i.chooseCallGuests(ctx, o.q, e.Workspace, kept, list); err != nil {
		return nil, nil, err
	}
	choices := slicesteroid.Map(kept, func(a ExternalAttendee) *bool { return a.CanJoinCall })
	for _, in := range added {
		choices = append(choices, in.CanJoinCall)
	}
	if err := checkCallChoices(choices); err != nil {
		return nil, nil, err
	}
	if err := i.checkInvites(ctx, e.Workspace, added); err != nil {
		return nil, nil, err
	}
	if err := i.cancelExternal(ctx, o, e, e.Revision, nil, removed); err != nil {
		return nil, nil, err
	}
	invited, err := i.inviteExternal(ctx, o, e, added, actor)
	return kept, invited, err
}

// cancelExternal withdraws the invitations of people invited by email to
// an event deleted, or taken off it, and mails them. Their calendar file
// cancels the event at `revision`.
func (i *Instance) cancelExternal(
	ctx context.Context,
	o *op,
	e Event,
	revision int32,
	occurrence *time.Time,
	list []ExternalAttendee,
) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]types.IDV7, 0, len(list))
	for _, a := range list {
		ids = append(ids, a.ID)
	}
	if err := o.q.CancelExternalAttendees(ctx, &repository.CancelExternalAttendeesParams{
		Workspace: e.Workspace, Ids: ids, Title: e.Title,
	}); err != nil {
		return i.dbErr("withdraw invitations by email", err)
	}
	gone := e
	gone.Status, gone.Revision = repository.CalendarEventStatusCancelled, revision
	return i.mailExternal(ctx, o, externalMail{
		kind: mails.CalendarCancelled, about: e, occurrence: occurrence, gone: &gone,
	}, list)
}

// updateExternal applies a change of an event to the people invited to it
// by email, and tells them: asked again when the time of all of it
// changed, invited to the new series a `following` change starts. `list`
// replaces them when given. Returns who was added.
func (i *Instance) updateExternal(
	ctx context.Context,
	o *op,
	t target,
	c change,
	list *[]ExternalInvite,
	actor Actor,
) ([]ExternalAttendee, error) {
	before := t.event
	loaded, err := i.external(ctx, o.q, before.Workspace, []types.IDV7{before.ID})
	if err != nil {
		return nil, err
	}
	people := loaded[before.ID]
	m := externalMail{kind: c.kind, about: c.event, series: []types.IDV7{before.ID}}
	switch {
	case len(people) == 0 || t.scope == ScopeOne:
	case c.event.ID != before.ID:
		// A new series: they get a new link for it, and keep the one of
		// the series cut.
		if people, err = i.copyExternal(ctx, o.q, c.event, people, c.timing); err != nil {
			return nil, err
		}
		m.series = append(m.series, c.event.ID)
	case c.timing:
		if err = o.q.ResetExternalAnswers(ctx, &repository.ResetExternalAnswersParams{
			Workspace: before.Workspace, Event: before.ID,
		}); err != nil {
			return nil, i.dbErr("ask people invited by email again", err)
		}
		for n := range people {
			people[n].askAgain()
		}
	}
	var added []ExternalAttendee
	if list != nil {
		if people, added, err = i.replaceExternal(ctx, o, c.event, people, *list, actor); err != nil {
			return nil, err
		}
	}
	if len(loaded[before.ID])+len(added) == 0 {
		return nil, nil
	}
	tokens, err := i.updateCallGuests(ctx, o, t, c.event)
	if err != nil {
		return nil, err
	}
	if err = i.mailInvited(ctx, o, c.event, added, tokens); err != nil {
		return nil, err
	}
	// The description is not shared with them: a change of it alone says
	// nothing to them.
	if c.tellExternal || len(m.series) > 1 {
		m.timing, m.callTokens = c.timing, tokens
		return added, i.mailExternal(ctx, o, m, people)
	}
	return added, i.mailCallGuests(ctx, o, c.event, m.series[len(m.series)-1], people, tokens)
}

// copyExternal invites people to the new series that goes on from theirs,
// with their answers, or anew when its time changed.
func (i *Instance) copyExternal(
	ctx context.Context,
	q repository.Querier,
	e Event,
	list []ExternalAttendee,
	again bool,
) ([]ExternalAttendee, error) {
	out := make([]ExternalAttendee, 0, len(list))
	for _, a := range list {
		if again {
			a.askAgain()
		}
		row, err := q.InsertExternalAttendee(ctx, &repository.InsertExternalAttendeeParams{
			Workspace: e.Workspace, Event: e.ID, Email: a.Email, Title: e.Title, Answer: a.Answer,
			Comment: a.Comment, AskedAgain: a.AskedAgain, AnsweredAt: db.FromTimePTR(a.AnsweredAt),
			CanJoinCall: db.FromBoolPTR(a.CanJoinCall),
		})
		if err != nil {
			return nil, i.dbErr("invite people to a new series", err)
		}
		out = append(out, externalFromDB(row))
	}
	return out, nil
}

// externalMail is what people invited by email are told.
type externalMail struct {
	kind mails.CalendarMailKind
	// about is the event, or the occurrence, the mail tells of, at
	// `occurrence` when given.
	about      Event
	occurrence *time.Time
	// timing tells the time changed.
	timing bool
	// series are the events and series the calendar file holds, as they
	// are now; gone, instead, the one cancelled.
	series []types.IDV7
	gone   *Event
	// callTokens are the secrets of the links to the call of the last of
	// `series`, by address, of those who may join it from now on.
	callTokens map[string]string
}

// mailExternal mails people invited by email about an event, in the
// transaction of the change, when mailing is on: each with a link of their
// own, and the event as a calendar file.
func (i *Instance) mailExternal(ctx context.Context, o *op, m externalMail, to []ExternalAttendee) error {
	to, err := i.mailable(ctx, o, m.about.Workspace, to, m.kind)
	if err != nil || len(to) == 0 {
		return err
	}
	w, err := i.workspaces.Get(ctx, m.about.Workspace, o.tx)
	if err != nil {
		return fmt.Errorf("failed to load the workspace: %w", err)
	}
	organizer, l := i.organizerOf(ctx, o.tx, w, &m.about)
	file, err := i.externalFile(ctx, o, w, l, m, to)
	if err != nil {
		return err
	}
	for _, a := range to {
		calendar, fileErr := file.of(a.Email)
		if fileErr != nil {
			return fileErr
		}
		token := ""
		if m.kind != mails.CalendarCancelled {
			if token, err = i.answerLink(ctx, o, m.about.Workspace, a.ID); err != nil {
				return err
			}
		}
		msg, mailErr := mails.CalendarExternalEvent(l, w, m.kind, a.Email, token, calendar, mails.CalendarMailEvent{
			ID: m.about.ID, Title: m.about.Title, When: when(m.about, m.occurrence), Location: m.about.Location,
			Repeats: m.about.Recurrence != "" && m.occurrence == nil, AnswerAgain: m.timing && a.AskedAgain,
			Organizer: organizer, CallToken: m.callTokens[a.Email],
		})
		if mailErr != nil {
			return mailErr
		}
		if _, err = i.mailing.NewMail(ctx, msg, o.tx); err != nil {
			return fmt.Errorf("failed to queue a calendar mail: %w", err)
		}
	}
	return nil
}

// answerLink makes a link to answer, of someone invited by email: its
// secret token.
func (i *Instance) answerLink(ctx context.Context, o *op, workspace, attendee types.IDV7) (string, error) {
	token, hash, err := newFeedToken()
	if err != nil {
		return "", err
	}
	if err = o.q.InsertExternalLink(ctx, &repository.InsertExternalLinkParams{
		TokenHash: hash, Workspace: workspace, Attendee: attendee,
	}); err != nil {
		return "", i.dbErr("keep an answer link", err)
	}
	return token, nil
}

// mailable gives who to mail about an event: nobody while mailing is off,
// and not those who were told of too many changes today. Invitations have
// their own limits.
func (i *Instance) mailable(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	to []ExternalAttendee,
	kind mails.CalendarMailKind,
) ([]ExternalAttendee, error) {
	if len(to) == 0 || !i.mailing.Enabled(ctx) {
		return nil, nil
	}
	if kind == mails.CalendarInvited {
		return to, nil
	}
	emails := make([]string, 0, len(to))
	for _, a := range to {
		emails = append(emails, a.Email)
	}
	allowed, err := i.guests.CountMails(ctx, o.tx, workspace, emails, kind == mails.CalendarCancelled)
	if err != nil {
		return nil, err
	}
	out := make([]ExternalAttendee, 0, len(to))
	for _, a := range to {
		if allowed[a.Email] {
			out = append(out, a)
		}
	}
	return out, nil
}

// askAgain clears an answer, noting there was one.
func (a *ExternalAttendee) askAgain() {
	a.AskedAgain = a.AskedAgain || a.Answer != repository.CalendarAnswerNeedsAction
	a.Answer, a.Comment, a.AnsweredAt = repository.CalendarAnswerNeedsAction, "", nil
}

// linkState is what an answer link shows at `now`; `e` is nil when it is
// gone.
func linkState(
	w workspaces.Workspace,
	e *Event,
	a *repository.CalendarsExternalAttendee,
	now time.Time,
) LinkState {
	if e == nil || e.Status == repository.CalendarEventStatusCancelled {
		return LinkCancelled
	}
	end := e.LastEnd
	if end != nil && e.AllDay {
		// The last day ends later west of UTC.
		end = new(end.Add(allDaySlack))
	}
	switch {
	case end != nil && !end.After(now):
		return LinkPassed
	case w.State() == repository.WorkspaceStateReadOnly:
		return LinkReadOnly
	case a.AskedAgain:
		return LinkChanged
	}
	return LinkActive
}

func externalFromDB(r *repository.CalendarsExternalAttendee) ExternalAttendee {
	return ExternalAttendee{
		ID: r.ID, Email: r.Email, Answer: r.Answer, Comment: r.Comment, AnsweredAt: db.ToTimePTR(r.AnsweredAt),
		AskedAgain: r.AskedAgain, CanJoinCall: db.ToBoolPTR(r.CanJoinCall),
	}
}
