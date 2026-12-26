package calendars_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// externalFlow runs the calendars on real SQL, with someone invited by
// email, and keeps the mails queued.
type externalFlow struct {
	*calendars.Instance

	m     *mocks
	tx    pgx.Tx
	ws    types.IDV7
	me    calendars.Actor
	cal   types.IDV7
	mails []*mailing.Message
	state repository.WorkspaceState
	// flooded are the addresses that got too many mails today.
	flooded map[string]bool
}

var linkToken = regexp.MustCompile(`#t=([^&]+)&a=yes$`)

func newExternalFlow(t *testing.T) *externalFlow {
	t.Helper()
	tx := testhelpers.RealDBTx(t, "20261217100716_create_calendars_external_attendees.sql")
	_, m := getInstance(t)
	f := &externalFlow{
		m: m, tx: tx, ws: types.NewIDV7Random(), cal: types.NewIDV7Random(), state: repository.WorkspaceStateActive,
		me: calendars.Actor{User: types.NewIDV7Random()},
	}
	ctx := context.Background()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, []any{f.ws, f.ws.String()}},
		{`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			[]any{f.me.User, f.me.User.String() + "@busy.test"}},
		{`INSERT INTO calendars (workspace, id, kind, owner, name, visibility)
			VALUES ($1, $2, 'personal', $3, 'Work', 'public')`, []any{f.ws, f.cal, f.me.User}},
	} {
		_, err := tx.Exec(ctx, q.sql, q.args...)
		require.NoError(t, err)
	}
	w := wsMocks.NewWorkspace(t)
	w.On("ID").Return(f.ws).Maybe()
	w.On("NullID").Return(types.NewNullIDV7FromIDV7(&f.ws)).Maybe()
	w.On("Name").Return("Acme").Maybe()
	w.On("URL", mock.Anything).Return("https://acme.busy.test", nil).Maybe()
	w.On("State").Return(func() repository.WorkspaceState { return f.state }).Maybe()
	m.workspaceSettings.On("Bool", mock.Anything, f.ws, calendars.WorkspaceEnabled).Return(true, nil).Maybe()
	m.workspaces.On("Get", mock.Anything, f.ws, mock.Anything).Return(w, nil).Maybe()
	m.workspaces.On("Get", mock.Anything, f.ws).Return(w, nil).Maybe()
	m.workspaces.On("ActiveMembersByEmail", mock.Anything, f.ws, mock.Anything).
		Return(map[string]types.IDV7{}, nil).Maybe()
	m.users.On("Get", mock.Anything, f.me.User, mock.Anything).
		Return(testhelpers.GetTestUser(t, f.me.User), nil).Maybe()
	m.users.On("Get", mock.Anything, f.me.User).Return(testhelpers.GetTestUser(t, f.me.User), nil).Maybe()
	m.guests.On("CountInvitations", mock.Anything, mock.Anything, f.ws, f.me.User, mock.Anything).Return(nil).Maybe()
	m.guests.On("CountMails", mock.Anything, mock.Anything, f.ws, mock.Anything, mock.Anything).
		Return(func(
			_ context.Context, _ pgx.Tx, _ types.IDV7, emails []string, _ bool,
		) (map[string]bool, error) {
			out := map[string]bool{}
			for _, e := range emails {
				out[e] = !f.flooded[e]
			}
			return out, nil
		}).Maybe()
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.notifications.On("Notify", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	m.mailing.On("Enabled", mock.Anything).Return(true).Maybe()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { f.mails = append(f.mails, args.Get(1).(*mailing.Message)) }).
		Return(types.NewIDV7Random(), nil).Maybe()
	f.Instance = calendars.New(
		m.broker,
		m.workspaceSettings,
		m.projects,
		m.workspaces,
		m.users,
		m.mailing,
		m.workHours,
		m.notifications,
		m.integrations,
		m.plans,
		m.guests,
		m.chats,
		m.callBots,
		db.NewDB(tx, tx),
		m.cache,
		zap.NewNop(),
	)
	return f
}

// sent returns the mails queued since the last call.
func (f *externalFlow) sent() []*mailing.Message {
	out := f.mails
	f.mails = nil
	return out
}

// unfolded is a calendar file with its long lines in one piece.
func unfolded(file string) string {
	return strings.ReplaceAll(file, "\r\n ", "")
}

// token is the secret of the answer links of a mail.
func token(t *testing.T, m *mailing.Message) string {
	t.Helper()
	require.Len(t, m.Data.Choices, 3)
	found := linkToken.FindStringSubmatch(m.Data.Choices[0].Link)
	require.Len(t, found, 2, m.Data.Choices[0].Link)
	return found[1]
}

func (f *externalFlow) create(t *testing.T, recurrence string, start time.Time, emails ...string) calendars.Event {
	t.Helper()
	var list []calendars.ExternalInvite
	for _, e := range emails {
		list = append(list, calendars.ExternalInvite{Email: e})
	}
	e, err := f.CreateEvent(t.Context(), f.ws, f.cal, calendars.EventParams{
		Title: "Review", Description: "Internal notes", Location: "Room 4", Start: start, End: start.Add(time.Hour),
		Recurrence: recurrence, External: list,
	}, f.me)
	require.NoError(t, err)
	return e
}

func Test_Instance_External_SQL(t *testing.T) {
	start := time.Now().UTC().Truncate(24 * time.Hour).Add(33 * time.Hour)

	t.Run("invited, answers, asked again, then cancelled with the event", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.create(t, "", start, " John.Smith@Example.com", "john.smith@example.com")
		require.Len(t, e.External, 1, "once, whatever the case")

		mails := f.sent()
		require.Len(t, mails, 1)
		assert.Equal(t, "john.smith@example.com", mails[0].Address)
		file := mails[0].Data.Calendar
		assert.Contains(t, file, "METHOD:PUBLISH")
		assert.Contains(t, file, "UID:"+e.UID)
		assert.Contains(t, file, "SUMMARY:Review")
		assert.NotContains(t, file, "Internal notes")
		assert.NotContains(t, file, "ATTENDEE")
		assert.NotContains(t, file, "@busy.test")
		assert.NotContains(t, file, "URL:", "no call")
		first := token(t, mails[0])

		_, err := f.EventByLink(t.Context(), "unknown")
		require.ErrorIs(t, err, calendars.ErrNoSuchLink)
		got, err := f.EventByLink(t.Context(), first)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkActive, got.State)
		assert.Equal(t, repository.CalendarAnswerNeedsAction, got.Attendee.Answer, "reading answers nothing")

		got, err = f.AnswerByLink(t.Context(), first, repository.CalendarAnswerAccepted, "See you", got.Event.Revision)
		require.NoError(t, err)
		assert.Equal(t, repository.CalendarAnswerAccepted, got.Attendee.Answer)
		read, err := f.Event(t.Context(), f.ws, e.ID, f.me)
		require.NoError(t, err)
		require.Len(t, read.External, 1)
		assert.Equal(t, "See you", read.External[0].Comment)

		// Another time: asked again, with the first link still working.
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil, calendars.UpdateEventParams{
			Start: new(start.Add(time.Hour)), End: new(start.Add(2 * time.Hour)),
		}, f.me)
		require.NoError(t, err)
		mails = f.sent()
		require.Len(t, mails, 1)
		assert.Contains(t, mails[0].Data.Calendar, "SEQUENCE:1")
		assert.Len(t, mails[0].Data.Lines, 1, "asked to answer again")
		assert.NotEqual(t, first, token(t, mails[0]))
		_, err = f.AnswerByLink(t.Context(), first, repository.CalendarAnswerAccepted, "", 0)
		require.ErrorIs(t, err, calendars.ErrEventChanged)
		got, err = f.EventByLink(t.Context(), first)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkChanged, got.State)
		got, err = f.AnswerByLink(t.Context(), first, repository.CalendarAnswerDeclined, "", got.Event.Revision)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkActive, got.State)

		// The description is not shared: changing it tells them nothing.
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil,
			calendars.UpdateEventParams{Description: new("More notes")}, f.me)
		require.NoError(t, err)
		assert.Empty(t, f.sent())

		f.state = repository.WorkspaceStateReadOnly
		got, err = f.EventByLink(t.Context(), first)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkReadOnly, got.State)
		_, err = f.AnswerByLink(t.Context(), first, repository.CalendarAnswerAccepted, "", got.Event.Revision)
		require.ErrorIs(t, err, calendars.ErrNotAnswerable)
		f.state = repository.WorkspaceStateLocked
		_, err = f.EventByLink(t.Context(), first)
		require.ErrorIs(t, err, calendars.ErrLinkUnavailable)
		f.state = repository.WorkspaceStateActive

		// The link outlives the event.
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, "", nil, f.me))
		mails = f.sent()
		require.Len(t, mails, 1)
		assert.Empty(t, mails[0].Data.Choices)
		assert.Contains(t, mails[0].Data.Calendar, "STATUS:CANCELLED")
		assert.Contains(t, mails[0].Data.Calendar, "SEQUENCE:3")
		got, err = f.EventByLink(t.Context(), first)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkCancelled, got.State)
		assert.Equal(t, "Review", got.Title)
		assert.Nil(t, got.Event)
		_, err = f.AnswerByLink(t.Context(), first, repository.CalendarAnswerAccepted, "", 2)
		require.ErrorIs(t, err, calendars.ErrNotAnswerable)
	})

	t.Run("the list replaced: who leaves is told, who comes is invited, who stays is left alone", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.create(t, "", start, "ann@example.com", "bob@example.com")
		old := token(t, f.sent()[1])
		list := []calendars.ExternalInvite{{Email: "ANN@example.com"}, {Email: "cleo@example.com"}}
		got, err := f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil,
			calendars.UpdateEventParams{External: &list}, f.me)
		require.NoError(t, err)
		require.Len(t, got.External, 2)
		mails := f.sent()
		require.Len(t, mails, 2)
		assert.Equal(t, "bob@example.com", mails[0].Address)
		assert.Contains(t, mails[0].Data.Calendar, "STATUS:CANCELLED")
		assert.Equal(t, "cleo@example.com", mails[1].Address)
		link, err := f.EventByLink(t.Context(), old)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkCancelled, link.State)
		assert.Nil(t, link.Event, "no longer theirs to read")

		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeAll, nil,
			calendars.UpdateEventParams{External: &list}, calendars.Actor{User: types.NewIDV7Random()})
		require.Error(t, err, "only the organizer")
	})

	t.Run("a series cut: a new link for the new one, the old one kept", func(t *testing.T) {
		f := newExternalFlow(t)
		e := f.create(t, "FREQ=DAILY", start, "ann@example.com")
		old := token(t, f.sent()[0])
		_, err := f.AnswerByLink(t.Context(), old, repository.CalendarAnswerAccepted, "", 0)
		require.NoError(t, err)

		third := start.AddDate(0, 0, 2)
		next, err := f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeFollowing, &third,
			calendars.UpdateEventParams{Start: new(third.Add(time.Hour)), End: new(third.Add(2 * time.Hour))}, f.me)
		require.NoError(t, err)
		mails := f.sent()
		require.Len(t, mails, 1)
		file := mails[0].Data.Calendar
		assert.Equal(t, 2, strings.Count(file, "BEGIN:VEVENT"), "the series cut, and the new one")
		assert.Contains(t, file, "UNTIL=")

		got, err := f.EventByLink(t.Context(), token(t, mails[0]))
		require.NoError(t, err)
		assert.Equal(t, next.ID, got.Event.ID)
		assert.Equal(t, calendars.LinkChanged, got.State)
		got, err = f.EventByLink(t.Context(), old)
		require.NoError(t, err)
		assert.Equal(t, e.ID, got.Event.ID)
		assert.Equal(t, repository.CalendarAnswerAccepted, got.Attendee.Answer)

		// One occurrence changed keeps their answer, and tells them.
		moved := start.AddDate(0, 0, 1)
		_, err = f.UpdateEvent(t.Context(), f.ws, e.ID, calendars.ScopeOne, &moved,
			calendars.UpdateEventParams{Location: new("Room 5")}, f.me)
		require.NoError(t, err)
		mails = f.sent()
		require.Len(t, mails, 1)
		assert.Contains(t, mails[0].Data.Calendar, "RECURRENCE-ID")
		got, err = f.EventByLink(t.Context(), old)
		require.NoError(t, err)
		assert.Equal(t, repository.CalendarAnswerAccepted, got.Attendee.Answer)

		// The series cut at its first occurrence goes: its link says so.
		require.NoError(t, f.DeleteEvent(t.Context(), f.ws, e.ID, calendars.ScopeFollowing, &start, f.me))
		got, err = f.EventByLink(t.Context(), old)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkCancelled, got.State)
	})

	t.Run("an event gone another way, and one that is over", func(t *testing.T) {
		f := newExternalFlow(t)
		f.create(t, "", start, "ann@example.com")
		link := token(t, f.sent()[0])
		_, err := f.tx.Exec(t.Context(), `DELETE FROM calendars WHERE workspace = $1 AND id = $2`, f.ws, f.cal)
		require.NoError(t, err)
		got, err := f.EventByLink(t.Context(), link)
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkCancelled, got.State)

		f = newExternalFlow(t)
		f.create(t, "", start.AddDate(0, 0, -10), "ann@example.com")
		got, err = f.EventByLink(t.Context(), token(t, f.sent()[0]))
		require.NoError(t, err)
		assert.Equal(t, calendars.LinkPassed, got.State)
	})
}
