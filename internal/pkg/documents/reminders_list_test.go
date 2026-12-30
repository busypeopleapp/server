package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// reminderColumns are the columns of a reminder with its page's and chat's
// names, its member's time zone and when it is due.
var reminderColumns = []string{
	"id",
	"workspace",
	"document",
	"user",
	"mention_key",
	"remind_date",
	"remind_time",
	"zone",
	"created_at",
	"sent_at",
	"block",
	"source",
	"disabled_at",
	"chat",
	"message",
	"note",
	"done",
	"task",
	"created_by",
	"done_at",
	"description",
	"document_name",
	"chat_name",
	"user_zone",
	"due_at",
}

func Test_Instance_ListReminders(t *testing.T) {
	ws, user, doc, block, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	due := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)

	t.Run("overdue to-dos come with their page, block, done state and due time", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("Europe/Paris", nil).Once()
		m.read.ExpectQuery("-- name: SelectUserReminders").
			WithArgs(ws, int32(20), int32(0), "Europe/Paris", user, "overdue", true, []types.IDV7(nil),
				[]types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil)).
			WillReturnRows(pgxmock.NewRows(append(append([]string{}, reminderColumns...), "full_count")).
				AddRow(id, ws, types.NewNullIDV7FromIDV7(&doc), user, "2026-12-24||", db.FromDate(day), pgtype.Time{},
					pgtype.Text{}, time.Now(), db.FromTime(due), types.NewNullIDV7FromIDV7(&block),
					repository.DocumentReminderSourceTodo, pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{},
					pgtype.Text{}, false, types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}, pgtype.Text{}, db.NullString("Spec"), pgtype.Text{},
					db.NullString("Europe/Paris"), due, int64(4)),
			)

		list, total, err := i.ListReminders(t.Context(), documents.ListRemindersParams{
			Workspace: ws, Viewer: documents.Viewer{User: user, Admin: true}, State: documents.ReminderOverdue,
			Limit: 20,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(4), total)
		require.Len(t, list, 1)
		r := list[0]
		assert.Equal(t, "Spec", r.DocumentName)
		assert.Equal(t, block, r.Block.IDV7)
		assert.Equal(t, documents.ReminderTodo, r.Source)
		assert.False(t, r.Done)
		assert.Nil(t, r.DoneAt)
		assert.True(t, r.DueAt.Equal(due))
		assert.NotNil(t, r.SentAt)
	})

	t.Run("a count is the list's total", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("", nil).Once()
		m.read.ExpectQuery("-- name: SelectUserReminders").
			WithArgs(ws, int32(1), int32(0), "UTC", user, "overdue", true, []types.IDV7(nil), []types.IDV7(nil),
				[]types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil)).
			WillReturnRows(pgxmock.NewRows(append(append([]string{}, reminderColumns...), "full_count")))

		count, err := i.CountReminders(t.Context(), documents.ListRemindersParams{
			Workspace: ws, Viewer: documents.Viewer{User: user, Admin: true}, State: documents.ReminderOverdue,
		})
		require.NoError(t, err)
		assert.Zero(t, count)
	})
}

func Test_Instance_SetReminderDisabled(t *testing.T) {
	ws, user, doc, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	// Far ahead: marking a reminder done tells whether it is due by now.
	day := time.Date(2099, 12, 24, 0, 0, 0, 0, time.UTC)
	due := time.Date(2099, 12, 24, 10, 0, 0, 0, time.UTC)
	rowDone := func(sent, disabled pgtype.Timestamptz, done bool, doneAt pgtype.Timestamptz) []any {
		return []any{
			id,
			ws,
			types.NewNullIDV7FromIDV7(&doc),
			user,
			"2099-12-24|10:00|",
			db.FromDate(day),
			pgtype.Time{Microseconds: int64(10 * time.Hour / time.Microsecond), Valid: true},
			pgtype.Text{},
			time.Now(),
			sent,
			types.NullIDV7{},
			repository.DocumentReminderSourceMention,
			disabled,
			types.NullIDV7{},
			types.NullIDV7{},
			pgtype.Text{},
			done,
			types.NullIDV7{},
			types.NullIDV7{},
			doneAt,
			pgtype.Text{},
			db.NullString("Spec"),
			pgtype.Text{},
			db.NullString("UTC"),
			due,
		}
	}
	row := func(sent, disabled pgtype.Timestamptz) []any {
		return rowDone(sent, disabled, false, pgtype.Timestamptz{})
	}
	expectRead := func(m mocks, values []any) {
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.write.ExpectQuery("-- name: SelectUserReminder").WithArgs(id, ws, user, "UTC").
			WillReturnRows(pgxmock.NewRows(reminderColumns).AddRow(values...))
	}

	// expectSeen reads whether the caller, an admin or in nothing, sees the
	// reminder's page.
	expectSeen := func(t *testing.T, m mocks, admin bool) {
		t.Helper()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws}.values()...))
		w := wsMocks.NewWorkspace(t)
		m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
		w.On("IsAdmin", mock.Anything, user, mock.Anything).Return(admin, nil).Once()
		if !admin {
			expectLoad(m.write, ws, user, viewerState{})
			m.write.ExpectQuery("-- name: SelectOwnedDocuments").WithArgs(user, []types.IDV7{doc}).
				WillReturnRows(pgxmock.NewRows([]string{"document"}))
			m.write.ExpectQuery("-- name: SelectDocumentsAccessEntries").WithArgs([]types.IDV7{doc}).
				WillReturnRows(pgxmock.NewRows(aclColumns))
		}
	}

	t.Run("a reminder of a page they no longer see does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		for _, set := range []func() (documents.Reminder, error){
			func() (documents.Reminder, error) { return i.SetReminderDisabled(t.Context(), ws, user, id, true) },
			func() (documents.Reminder, error) { return i.SetReminderDone(t.Context(), ws, user, id, true) },
		} {
			m.write.ExpectBegin()
			expectRead(m, row(pgtype.Timestamptz{}, pgtype.Timestamptz{}))
			expectSeen(t, m, false)
			m.write.ExpectRollback()
			_, err := set()
			require.ErrorIs(t, err, documents.ErrNoSuchReminder)
		}
	})

	t.Run("a reminder of the caller is turned off, and they are told", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectRead(m, row(pgtype.Timestamptz{}, pgtype.Timestamptz{}))
		expectSeen(t, m, true)
		m.write.ExpectExec("-- name: SetReminderDisabled").WithArgs(id, ws, user, true).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectRead(m, row(pgtype.Timestamptz{}, db.FromTime(time.Now())))
		expectLiveReminders(m, user)
		m.write.ExpectCommit()

		r, err := i.SetReminderDisabled(t.Context(), ws, user, id, true)
		require.NoError(t, err)
		assert.NotNil(t, r.DisabledAt)
		assert.Equal(t, "10:00", r.Time)
		assert.False(t, r.Done)
		assert.True(t, r.DueAt.Equal(due))
	})

	t.Run("a reminder is marked done, even sent; a to-do's is refused", func(t *testing.T) {
		i, m := getInstance(t)
		sent := db.FromTime(time.Now())
		m.write.ExpectBegin()
		expectRead(m, row(sent, pgtype.Timestamptz{}))
		expectSeen(t, m, true)
		// Not due yet: nothing to settle.
		m.write.ExpectExec("-- name: SetReminderDone").WithArgs(id, ws, user, true, false).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectRead(m, rowDone(sent, pgtype.Timestamptz{}, true, db.FromTime(time.Now())))
		expectLiveReminders(m, user)
		m.write.ExpectCommit()

		r, err := i.SetReminderDone(t.Context(), ws, user, id, true)
		require.NoError(t, err)
		assert.True(t, r.Done)
		assert.NotNil(t, r.DoneAt)

		todo := row(pgtype.Timestamptz{}, pgtype.Timestamptz{})
		todo[11] = repository.DocumentReminderSourceTodo
		m.write.ExpectBegin()
		expectRead(m, todo)
		expectSeen(t, m, true)
		m.write.ExpectRollback()
		_, err = i.SetReminderDone(t.Context(), ws, user, id, true)
		require.ErrorIs(t, err, documents.ErrTodoReminder)
	})

	t.Run("another member's reminder does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.write.ExpectQuery("-- name: SelectUserReminder").WithArgs(id, ws, user, "UTC").WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()
		_, err := i.SetReminderDisabled(t.Context(), ws, user, id, true)
		require.ErrorIs(t, err, documents.ErrNoSuchReminder)
	})

	t.Run("a sent reminder cannot change", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectRead(m, row(db.FromTime(time.Now()), pgtype.Timestamptz{}))
		expectSeen(t, m, true)
		m.write.ExpectRollback()
		_, err := i.SetReminderDisabled(t.Context(), ws, user, id, false)
		require.ErrorIs(t, err, documents.ErrReminderSent)
	})
}

func Test_Instance_CreateReminder(t *testing.T) {
	ws, user, chat, message, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	at := pgtype.Time{Microseconds: int64(14*time.Hour+30*time.Minute) / int64(time.Microsecond), Valid: true}
	params := documents.CreateReminderParams{
		Workspace: ws,
		User:      user,
		CreatedBy: user,
		Chat:      types.NewNullIDV7FromIDV7(&chat),
		Message:   types.NewNullIDV7FromIDV7(&message),
		Note:      "Call Bob",
		Date:      day,
		Time:      "14:30",
		Zone:      "Europe/Paris",
	}

	t.Run("a reminder is set from a chat, and its member told", func(t *testing.T) {
		i, m := getInstance(t)
		due := time.Date(2026, 12, 24, 13, 30, 0, 0, time.UTC)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountUpcomingSetReminders").WithArgs(ws, user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3)))
		m.write.ExpectQuery("-- name: InsertSetReminder").
			WithArgs(ws, user, db.FromDate(day), at, db.NullString("Europe/Paris"), types.NewNullIDV7FromIDV7(&chat),
				types.NewNullIDV7FromIDV7(&message), db.NullString("Call Bob"), types.NewNullIDV7FromIDV7(&user),
				pgtype.Text{}, repository.DocumentReminderSourceChat).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.write.ExpectQuery("-- name: SelectUserReminder").WithArgs(id, ws, user, "UTC").
			WillReturnRows(pgxmock.NewRows(reminderColumns).AddRow(id, ws, types.NullIDV7{}, user, "", db.FromDate(day),
				at, db.NullString("Europe/Paris"), time.Now(), pgtype.Timestamptz{}, types.NullIDV7{},
				repository.DocumentReminderSourceChat, pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&chat),
				types.NewNullIDV7FromIDV7(&message), db.NullString("Call Bob"), false, types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&user),
				pgtype.Timestamptz{}, pgtype.Text{}, pgtype.Text{}, db.NullString("ops"), db.NullString("UTC"), due),
			)
		expectLiveReminders(m, user)
		m.write.ExpectCommit()

		r, err := i.CreateReminder(t.Context(), params)
		require.NoError(t, err)
		assert.Equal(t, user, r.CreatedBy.IDV7)
		assert.Equal(t, documents.ReminderChat, r.Source)
		assert.False(t, r.Document.Valid)
		assert.Equal(t, "Call Bob", r.Note)
		assert.Equal(t, "ops", r.ChatName)
		assert.True(t, r.DueAt.Equal(due))
	})

	t.Run("a private chat's reminder takes no note", func(t *testing.T) {
		i, _ := getInstance(t)
		private := params
		private.Private = true
		_, err := i.CreateReminder(t.Context(), private)
		require.ErrorIs(t, err, documents.ErrPrivateNote)
	})

	t.Run("a bad time or zone is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, bad := range []documents.CreateReminderParams{
			{Workspace: ws, User: user, CreatedBy: user, Chat: types.NewNullIDV7FromIDV7(&chat), Date: day, Time: "25:99"},
			{Workspace: ws, User: user, CreatedBy: user, Chat: types.NewNullIDV7FromIDV7(&chat), Date: day, Zone: "Mars/Olympus"},
		} {
			_, err := i.CreateReminder(t.Context(), bad)
			require.ErrorIs(t, err, documents.ErrInvalidReminder)
		}
	})

	t.Run("too many reminders waiting are refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountUpcomingSetReminders").WithArgs(ws, user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(documents.MaxChatReminders)))
		m.write.ExpectRollback()
		_, err := i.CreateReminder(t.Context(), params)
		require.ErrorIs(t, err, documents.ErrTooManyReminders)
	})
}

func Test_Instance_RemindersForOthers(t *testing.T) {
	ws, julien, paul, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	params := documents.CreateReminderParams{
		Workspace: ws, User: paul, CreatedBy: julien, Chat: types.NewNullIDV7FromIDV7(&chat), Note: "blah", Date: day,
	}
	expectRecipient := func(m mocks, active, readable bool, set int64) {
		rows := pgxmock.NewRows([]string{"user"})
		if active {
			rows.AddRow(paul)
		}
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{paul}).WillReturnRows(rows)
		if !active {
			return
		}
		m.write.ExpectQuery("-- name: SelectReminderChatReadable").WithArgs(chat, paul).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(readable))
		if !readable {
			return
		}
		m.write.ExpectQuery("-- name: CountRemindersSetForOthers").WithArgs(ws, types.NewNullIDV7FromIDV7(&julien)).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(set))
	}

	t.Run("a member reminds another who reads the chat; both are told", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectRecipient(m, true, true, 2)
		m.write.ExpectQuery("-- name: CountUpcomingSetReminders").WithArgs(ws, paul).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertSetReminder").
			WithArgs(ws, paul, db.FromDate(day), pgtype.Time{}, pgtype.Text{}, types.NewNullIDV7FromIDV7(&chat),
				types.NullIDV7{}, db.NullString("blah"), types.NewNullIDV7FromIDV7(&julien),
				pgtype.Text{}, repository.DocumentReminderSourceChat).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.write.ExpectQuery("-- name: SelectUserReminder").WithArgs(id, ws, paul, "UTC").
			WillReturnRows(pgxmock.NewRows(reminderColumns).AddRow(id, ws, types.NullIDV7{}, paul, "", db.FromDate(day),
				pgtype.Time{}, pgtype.Text{}, time.Now(), pgtype.Timestamptz{}, types.NullIDV7{},
				repository.DocumentReminderSourceChat, pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&chat),
				types.NullIDV7{}, db.NullString("blah"), false, types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&julien),
				pgtype.Timestamptz{}, pgtype.Text{}, pgtype.Text{}, db.NullString("ops"), pgtype.Text{}, time.Now()),
			)
		expectLiveReminders(m, paul, julien)
		m.write.ExpectCommit()

		r, err := i.CreateReminder(t.Context(), params)
		require.NoError(t, err)
		assert.Equal(t, paul, r.User)
		assert.Equal(t, julien, r.CreatedBy.IDV7)
	})

	t.Run("someone not in the workspace, or not reading the chat, cannot be reminded", func(t *testing.T) {
		for _, readable := range []bool{false, true} {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			expectRecipient(m, readable, false, 0)
			m.write.ExpectRollback()
			_, err := i.CreateReminder(t.Context(), params)
			require.ErrorIs(t, err, documents.ErrNoSuchRecipient)
		}
	})

	t.Run("a member sets 50 reminders for others at most", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectRecipient(m, true, true, documents.MaxRemindersForOthers)
		m.write.ExpectRollback()
		_, err := i.CreateReminder(t.Context(), params)
		require.ErrorIs(t, err, documents.ErrTooManyReminders)
	})

	t.Run("the setter lists and cancels them; another's is not theirs", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.read.ExpectQuery("-- name: SelectRemindersSetForOthers").WithArgs(ws, int32(20), int32(0), "UTC", julien).
			WillReturnRows(pgxmock.NewRows(append(append([]string{}, reminderColumns...), "full_count")).
				AddRow(id, ws, types.NullIDV7{}, paul, "", db.FromDate(day), pgtype.Time{}, pgtype.Text{}, time.Now(),
					pgtype.Timestamptz{}, types.NullIDV7{}, repository.DocumentReminderSourceChat, pgtype.Timestamptz{},
					types.NewNullIDV7FromIDV7(&chat), types.NullIDV7{}, db.NullString("blah"), false,
					types.NullIDV7{}, types.NewNullIDV7FromIDV7(&julien), pgtype.Timestamptz{}, pgtype.Text{}, pgtype.Text{}, db.NullString("ops"),
					pgtype.Text{}, time.Now(), int64(1)),
			)
		list, total, err := i.ListRemindersSetForOthers(t.Context(), ws, julien, 20, 0)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, list, 1)
		assert.Equal(t, paul, list[0].User)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: DeleteReminderSetForOther").WithArgs(id, ws, julien).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(paul))
		expectLiveReminders(m, paul, julien)
		m.write.ExpectCommit()
		require.NoError(t, i.CancelReminder(t.Context(), ws, julien, id))

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: DeleteReminderSetForOther").WithArgs(id, ws, paul).
			WillReturnRows(pgxmock.NewRows([]string{"user"}))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.CancelReminder(t.Context(), ws, paul, id), documents.ErrNoSuchReminder)
	})
}

func Test_Instance_SetTaskRemindersDone(t *testing.T) {
	task, ws, alice, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.write.ExpectBegin()
	tx, err := m.write.Begin(t.Context())
	require.NoError(t, err)
	m.write.ExpectQuery("-- name: SetTaskRemindersDone").WithArgs(types.NewNullIDV7FromIDV7(&task), true).
		WillReturnRows(pgxmock.NewRows([]string{"workspace", "user"}).AddRow(ws, alice).AddRow(ws, bob).AddRow(ws, alice))
	expectLiveReminders(m, alice, bob)

	require.NoError(t, i.SetTaskRemindersDone(t.Context(), tx, task, true))
}

func Test_Instance_DescribeChatReminder(t *testing.T) {
	i, _ := getInstance(t)
	chat, julien := types.NewIDV7Random(), types.NewIDV7Random()
	for data, want := range map[string]string{
		`{"chat":"` + chat.String() + `","note":"blah","date":"2026-12-24","created_by":"` + julien.String() + `"}`: "Julien reminds you: blah",
		`{"chat":"` + chat.String() + `","date":"2026-12-24","created_by":"` + julien.String() + `"}`:               "Julien reminds you of a chat",
		`{"chat":"` + chat.String() + `","note":"blah","date":"2026-12-24"}`:                                        "Reminder: blah",
		`{"chat":"` + chat.String() + `","date":"2026-12-24"}`:                                                      "Reminder from a chat",
	} {
		got, ok := i.DescribeChatReminder(t.Context(), nil, notifications.Notification{Data: []byte(data)}, "Julien",
			i18n.DefaultLocale)
		require.True(t, ok)
		assert.Equal(t, want, got.Text)
	}
}

// expectLiveReminders stages a reminders.changed live event told only to
// users.
func expectLiveReminders(m mocks, users ...types.IDV7) {
	m.broker.On("Publish", mock.Anything, broker.ChannelDocuments,
		mock.MatchedBy(func(msg *messages.DocumentEvent) bool {
			return msg.EventType == documents.EventRemindersChanged && assert.ObjectsAreEqual(users, msg.Users)
		}),
		mock.Anything, mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func Test_Instance_CreateReminderAlone(t *testing.T) {
	ws, julien, paul, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	note := repository.DocumentReminderSourceNote
	// expectCreated expects a reminder set alone for `user` by `by`.
	expectCreated := func(m mocks, user, by types.IDV7) {
		m.write.ExpectQuery("-- name: CountUpcomingSetReminders").WithArgs(ws, user).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertSetReminder").
			WithArgs(ws, user, db.FromDate(day), pgtype.Time{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{},
				db.NullString("Send the slides"), types.NewNullIDV7FromIDV7(&by), pgtype.Text{}, note).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
		m.wsSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return("UTC", nil).Once()
		m.write.ExpectQuery("-- name: SelectUserReminder").WithArgs(id, ws, user, "UTC").
			WillReturnRows(pgxmock.NewRows(reminderColumns).AddRow(id, ws, types.NullIDV7{}, user, "", db.FromDate(day),
				pgtype.Time{}, pgtype.Text{}, time.Now(), pgtype.Timestamptz{}, types.NullIDV7{},
				note, pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, db.NullString("Send the slides"),
				false, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&by),
				pgtype.Timestamptz{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, time.Now()),
			)
	}

	t.Run("for oneself, without a chat", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectCreated(m, julien, julien)
		expectLiveReminders(m, julien)
		m.write.ExpectCommit()

		r, err := i.CreateReminder(t.Context(), documents.CreateReminderParams{
			Workspace: ws, User: julien, CreatedBy: julien, Note: "Send the slides", Date: day,
		})
		require.NoError(t, err)
		assert.Equal(t, documents.ReminderNote, r.Source)
		assert.False(t, r.Chat.Valid)
		assert.False(t, r.Document.Valid)
		assert.Equal(t, "Send the slides", r.Note)
	})

	t.Run("for another active member, without a chat to read", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{paul}).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(paul))
		m.write.ExpectQuery("-- name: CountRemindersSetForOthers").WithArgs(ws, types.NewNullIDV7FromIDV7(&julien)).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		expectCreated(m, paul, julien)
		expectLiveReminders(m, paul, julien)
		m.write.ExpectCommit()

		r, err := i.CreateReminder(t.Context(), documents.CreateReminderParams{
			Workspace: ws, User: paul, CreatedBy: julien, Note: "Send the slides", Date: day,
		})
		require.NoError(t, err)
		assert.Equal(t, paul, r.User)
		assert.Equal(t, julien, r.CreatedBy.IDV7)
	})

	t.Run("without a chat, a note is required", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.CreateReminder(t.Context(), documents.CreateReminderParams{
			Workspace: ws, User: julien, CreatedBy: julien, Date: day,
		})
		require.ErrorIs(t, err, documents.ErrNoteRequired)
	})

	t.Run("a member removed from the workspace cannot be reminded", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{paul}).
			WillReturnRows(pgxmock.NewRows([]string{"user"}))
		m.write.ExpectRollback()
		_, err := i.CreateReminder(t.Context(), documents.CreateReminderParams{
			Workspace: ws, User: paul, CreatedBy: julien, Note: "Send the slides", Date: day,
		})
		require.ErrorIs(t, err, documents.ErrNoSuchRecipient)
	})
}

func Test_Instance_DescribeNoteReminder(t *testing.T) {
	i, _ := getInstance(t)
	by := types.NewIDV7Random()
	data := []byte(`{"note":"Send the slides","created_by":"` + by.String() + `"}`)
	line, ok := i.DescribeNoteReminder(t.Context(), nil,
		notifications.Notification{Data: data, Actor: types.NewNullIDV7FromIDV7(&by)}, "Julien", i18n.DefaultLocale)
	require.True(t, ok)
	assert.Equal(t, "Julien reminds you: Send the slides", line.Text)
	assert.Equal(t, "Send the slides", line.Subject)
	line, ok = i.DescribeNoteReminder(t.Context(), nil, notifications.Notification{Data: data}, "", i18n.DefaultLocale)
	require.True(t, ok)
	assert.Equal(t, "Reminder: Send the slides", line.Text)
}
