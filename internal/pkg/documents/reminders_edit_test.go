package documents_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

// setReminder is a stored reminder, set alone unless it has a chat.
type setReminder struct {
	id, workspace, user, by types.IDV7
	source                  repository.DocumentReminderSource
	chat, document          types.NullIDV7
	note, description       string
	sent                    bool
	// unread is set when its member no longer reads its chat.
	unread bool
}

func (r setReminder) values() []any {
	sent := pgtype.Timestamptz{}
	if r.sent {
		sent = db.FromTime(time.Now())
	}
	return []any{
		r.id, r.workspace, r.document, r.user, "", db.FromDate(time.Date(2099, 1, 4, 0, 0, 0, 0, time.UTC)),
		pgtype.Time{}, pgtype.Text{}, time.Now(), sent, types.NullIDV7{}, r.source, pgtype.Timestamptz{}, r.chat,
		types.NullIDV7{}, db.NullString(r.note), false, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&r.by),
		pgtype.Timestamptz{}, db.NullString(r.description), pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
		time.Date(2099, 1, 4, 9, 0, 0, 0, time.UTC),
	}
}

func (r setReminder) expectRead(m mocks) {
	m.wsSettings.On("String", mock.Anything, r.workspace, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
	m.write.ExpectQuery("-- name: SelectUserReminder").WithArgs(r.id, r.workspace, r.user, "UTC").
		WillReturnRows(pgxmock.NewRows(reminderColumns).AddRow(r.values()...))
}

func Test_Instance_CreateReminder_Text(t *testing.T) {
	ws, user, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	base := documents.CreateReminderParams{
		Workspace: ws, User: user, CreatedBy: user, Date: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	}
	long := longNotes()[0]
	for name, tt := range map[string]struct {
		note         string
		description  *string
		stored, rest string
	}{
		"with a description, its lines kept": {" Call\nBob ", new(" About:\r\n- a\r\n\r\n- b "), "Call Bob", "About:\n- a\n\n- b"},
		"split, from an older client":        {long.raw, nil, long.note, long.description},
		"without one":                        {"Call Bob", new(""), "Call Bob", ""},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			r := setReminder{
				id: types.NewIDV7Random(), workspace: ws, user: user, by: user, source: documents.ReminderNote,
				note: tt.stored, description: tt.rest,
			}
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: CountUpcomingSetReminders").WithArgs(ws, user).
				WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
			m.write.ExpectQuery("-- name: InsertSetReminder").
				WithArgs(ws, user, db.FromDate(base.Date), pgtype.Time{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{},
					db.NullString(tt.stored), types.NewNullIDV7FromIDV7(&user), db.NullString(tt.rest),
					documents.ReminderNote).
				WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(r.id))
			r.expectRead(m)
			expectLiveReminders(m, user)
			m.write.ExpectCommit()
			p := base
			p.Note, p.Description = tt.note, tt.description
			got, err := i.CreateReminder(t.Context(), p)
			require.NoError(t, err)
			assert.Equal(t, tt.rest, got.Description)
		})
	}

	for name, tt := range map[string]struct {
		set  func(p *documents.CreateReminderParams)
		want error
	}{
		"a long note with a description": {func(p *documents.CreateReminderParams) {
			p.Note, p.Description = strings.Repeat("a", 141), new("")
		}, documents.ErrNoteTooLong},
		"a note over 1000 characters": {func(p *documents.CreateReminderParams) {
			p.Note = strings.Repeat("a", 1001)
		}, documents.ErrNoteTooLong},
		"a long description": {func(p *documents.CreateReminderParams) {
			p.Note, p.Description = "a", new(strings.Repeat("a", 4001))
		}, documents.ErrDescriptionTooLong},
		"a description without a note, even from a chat": {func(p *documents.CreateReminderParams) {
			p.Chat, p.Description = types.NewNullIDV7FromIDV7(&chat), new("a")
		}, documents.ErrNoteRequired},
		"a description in a private chat": {func(p *documents.CreateReminderParams) {
			p.Chat, p.Private, p.Description = types.NewNullIDV7FromIDV7(&chat), true, new("a")
		}, documents.ErrPrivateNote},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			i, _ := getInstance(t)
			p := base
			tt.set(&p)
			_, err := i.CreateReminder(t.Context(), p)
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func Test_Instance_UpdateReminder(t *testing.T) {
	ws, user, other, chat, page := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	alone := setReminder{
		id: types.NewIDV7Random(), workspace: ws, user: user, by: user, source: documents.ReminderNote,
		note: "Call Bob", description: "About the launch",
	}
	fromChat := alone
	fromChat.source, fromChat.chat = documents.ReminderChat, types.NewNullIDV7FromIDV7(&chat)
	params := documents.UpdateReminderParams{Workspace: ws, User: user, ID: alone.id}
	day := time.Date(2099, 2, 1, 0, 0, 0, 0, time.UTC)

	// change expects an update written with `args`, after the reminder's own.
	change := func(t *testing.T, r setReminder, p documents.UpdateReminderParams, private *bool, rows int64, args ...any) error {
		t.Helper()
		i, m := getInstance(t)
		m.write.ExpectBegin()
		r.expectRead(m)
		if r.chat.Valid {
			m.write.ExpectQuery("-- name: SelectReminderChatReadable").WithArgs(chat, user).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(!r.unread))
		}
		if private != nil {
			m.write.ExpectQuery("-- name: SelectReminderChatPrivate").WithArgs(chat).
				WillReturnRows(pgxmock.NewRows([]string{"private"}).AddRow(*private))
		}
		if args == nil {
			m.write.ExpectRollback()
		} else {
			m.write.ExpectExec("-- name: UpdateSetReminder").WithArgs(append([]any{r.id, ws, user}, args...)...).
				WillReturnResult(pgxmock.NewResult("UPDATE", rows))
			if rows == 0 {
				m.write.ExpectRollback()
			} else {
				r.expectRead(m)
				expectLiveReminders(m, user)
				m.write.ExpectCommit()
			}
		}
		_, err := i.UpdateReminder(t.Context(), p)
		return err
	}
	null := pgtype.Text{}

	t.Run("its text, and nothing else", func(t *testing.T) {
		p := params
		p.Note, p.Description = new("Call\nAnn"), new("")
		require.NoError(t, change(t, alone, p, nil, 1, db.FromString("Call Ann"),
			pgtype.Text{String: "", Valid: true}, pgtype.Date{}, false, pgtype.Time{}, null))
	})

	t.Run("its date, its time cleared, without its text checked again", func(t *testing.T) {
		p, long := params, fromChat
		p.Date, p.Time, p.Zone = &day, new(""), new("Europe/Paris")
		long.note, long.description = strings.Repeat("a", 900), ""
		require.NoError(t, change(t, long, p, nil, 1, null, null, db.FromDate(day), true, pgtype.Time{},
			db.FromString("Europe/Paris")))
	})

	t.Run("not from a chat they no longer read", func(t *testing.T) {
		p, left := params, fromChat
		p.Date, left.unread = &day, true
		require.ErrorIs(t, change(t, left, p, nil, 0), documents.ErrNoSuchReminder)
	})

	t.Run("not once sent, even meanwhile", func(t *testing.T) {
		p, sent := params, alone
		p.Note, sent.sent = new("a"), true
		require.ErrorIs(t, change(t, sent, p, nil, 0), documents.ErrReminderSent)
		require.ErrorIs(
			t,
			change(t, alone, p, nil, 0, db.FromString("a"), null, pgtype.Date{}, false, pgtype.Time{}, null),
			documents.ErrReminderSent,
		)
	})

	t.Run("not one of a page, nor set by another member", func(t *testing.T) {
		p := params
		p.Date = &day
		theirs, mention := alone, alone
		theirs.by = other
		mention.source, mention.document, mention.note = documents.ReminderMention, types.NewNullIDV7FromIDV7(&page), ""
		for _, r := range []setReminder{theirs, mention} {
			require.ErrorIs(t, change(t, r, p, nil, 0), documents.ErrReminderNotEditable)
		}
	})

	for name, tt := range map[string]struct {
		r       setReminder
		set     func(p *documents.UpdateReminderParams)
		private *bool
		want    error
	}{
		"no note alone":            {alone, func(p *documents.UpdateReminderParams) { p.Note = new(" ") }, nil, documents.ErrNoteRequired},
		"a description left alone": {fromChat, func(p *documents.UpdateReminderParams) { p.Note = new("") }, new(false), documents.ErrNoteRequired},
		"text in a private chat": {
			fromChat, func(p *documents.UpdateReminderParams) { p.Note = new("a") }, new(true),
			documents.ErrPrivateNote,
		},
		"a long note": {alone, func(p *documents.UpdateReminderParams) { p.Note = new(strings.Repeat("a", 141)) }, nil, documents.ErrNoteTooLong},
		"a bad time":  {alone, func(p *documents.UpdateReminderParams) { p.Time = new("25:00") }, nil, documents.ErrInvalidReminder},
		"a bad zone":  {alone, func(p *documents.UpdateReminderParams) { p.Zone = new("Mars/Olympus") }, nil, documents.ErrInvalidReminder},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			p := params
			tt.set(&p)
			require.ErrorIs(t, change(t, tt.r, p, tt.private, 0), tt.want)
		})
	}
}

func Test_Instance_SetReminder_LeftChat(t *testing.T) {
	user, chat := types.NewIDV7Random(), types.NewIDV7Random()
	r := setReminder{
		id: types.NewIDV7Random(), workspace: types.NewIDV7Random(), user: user, by: user,
		source: documents.ReminderChat, chat: types.NewNullIDV7FromIDV7(&chat), note: "Call Bob",
	}
	i, m := getInstance(t)
	for name, set := range map[string]func() (documents.Reminder, error){
		"disabled": func() (documents.Reminder, error) {
			return i.SetReminderDisabled(t.Context(), r.workspace, user, r.id, true)
		},
		"done": func() (documents.Reminder, error) {
			return i.SetReminderDone(t.Context(), r.workspace, user, r.id, true)
		},
	} {
		m.write.ExpectBegin()
		r.expectRead(m)
		m.write.ExpectQuery("-- name: SelectReminderChatReadable").WithArgs(chat, user).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
		m.write.ExpectRollback()
		_, err := set()
		require.ErrorIs(t, err, documents.ErrNoSuchReminder, name)
	}
}

func Test_Instance_DescribeReminder_Name(t *testing.T) {
	doc := types.NewIDV7Random()
	for profile, want := range map[documents.Profile]string{
		documents.ProfilePage:                 "Specs",
		documents.ProfileComment:              "a comment",
		documents.ProfileTaskDescription:      "a task description",
		documents.ProfileMilestoneDescription: "a milestone description",
	} {
		i, m := getInstance(t)
		row := docRow{ID: doc, Profile: repository.DocumentProfile(profile)}
		if profile == documents.ProfilePage {
			row.Name = "Specs"
		}
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.read.NewRows(documentRowColumns).AddRow(row.values()...))
		line, ok := i.DescribeReminder(t.Context(), nil, notifications.Notification{
			Data: []byte(`{"document":"` + doc.String() + `","date":"2026-12-24"}`),
		}, "", i18n.DefaultLocale)
		require.True(t, ok)
		assert.Equal(t, "Reminder: 2026-12-24 in "+want, line.Text)
		assert.Equal(t, want, line.Subject)
	}
}

func Test_Instance_GetReminder(t *testing.T) {
	ws, user, other, chat := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r := setReminder{
		id: types.NewIDV7Random(), workspace: ws, user: user, by: user, source: documents.ReminderChat,
		chat: types.NewNullIDV7FromIDV7(&chat), note: "Call Bob", description: "About\nthe launch",
	}
	// get reads r as `viewer`, who reads its chat or not (nil: not asked).
	get := func(t *testing.T, r *setReminder, viewer types.IDV7, readable *bool) (documents.Reminder, error) {
		t.Helper()
		i, m := getInstance(t)
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		rows := pgxmock.NewRows(reminderColumns)
		id := types.NewIDV7Random()
		if r != nil {
			id = r.id
			rows.AddRow(r.values()...)
		}
		m.read.ExpectQuery("-- name: SelectReachableReminder").WithArgs(id, ws, "UTC", viewer).WillReturnRows(rows)
		if readable != nil {
			m.read.ExpectQuery("-- name: SelectReminderChatReadable").WithArgs(chat, viewer).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(*readable))
		}
		return i.GetReminder(t.Context(), ws, documents.Viewer{User: viewer}, id)
	}

	got, err := get(t, &r, user, new(true))
	require.NoError(t, err)
	assert.Equal(t, "About\nthe launch", got.Description)
	assert.Equal(t, chat, got.Chat.IDV7)

	_, err = get(t, &r, user, new(false))
	require.ErrorIs(t, err, documents.ErrNoSuchReminder, "a chat they no longer read")
	_, err = get(t, nil, user, nil)
	require.ErrorIs(t, err, documents.ErrNoSuchReminder)

	theirs := r
	theirs.by = other
	_, err = get(t, &theirs, other, nil)
	require.NoError(t, err, "its setter reads it")
}

func Test_Instance_DescribeReminder_Excerpt(t *testing.T) {
	i, _ := getInstance(t)
	n := notifications.Notification{Data: []byte(`{"note":"Call Bob","excerpt":"About\n\nthe launch"}`)}
	for _, describe := range []notifications.Describer{i.DescribeNoteReminder, i.DescribeChatReminder} {
		line, ok := describe(t.Context(), nil, n, "", i18n.DefaultLocale)
		require.True(t, ok)
		assert.Equal(t, "Reminder: Call Bob", line.Text)
		assert.Equal(t, "About the launch", line.Excerpt)
	}
}
