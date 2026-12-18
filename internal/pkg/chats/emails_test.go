package chats_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var emailItemColumns = []string{
	"workspace", "user", "mode", "chat", "chat_kind", "chat_name", "message", "author", "body", "thread_root",
	"created_at", "total",
}

func TestInstance_EmailMode(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("batched by default", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectChatEmailPref").WithArgs(ws, me).WillReturnError(errNoRows)
		mode, err := i.EmailMode(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Equal(t, repository.ChatEmailModeBatched, mode)
	})

	t.Run("an unknown mode is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.SetEmailMode(t.Context(), ws, me, "hourly")
		require.ErrorIs(t, err, chats.ErrInvalidEmailMode)
	})
}

func TestInstance_SendEmails(t *testing.T) {
	now := time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC)

	t.Run("nothing when mailing is off", func(t *testing.T) {
		i, m := getInstance(t)
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		n, ran, err := i.SendEmails(t.Context(), now)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.False(t, ran)
	})

	t.Run("one email per user due; batched users online wait", func(t *testing.T) {
		i, m := getInstance(t)
		ws, chat, online, daily, alice := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random(), types.NewIDV7Random()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("chats.emails").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		m.write.ExpectQuery("-- name: SelectChatEmailItems").
			WithArgs(pgxmock.AnyArg(), now, now.Add(-24*time.Hour), now.Add(-chats.EmailBatchDelay),
				now.Add(-chats.EmailDailyGap), now.Add(-chats.EmailBatchGap), int32(10)).
			WillReturnRows(m.write.NewRows(emailItemColumns).
				AddRow(ws, online, repository.ChatEmailModeBatched, chat, repository.ChatKindDirect, db.NullString(""),
					types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&alice), db.FromString("hi"), types.NullIDV7{},
					now.Add(-time.Hour), int64(1)).
				AddRow(ws, daily, repository.ChatEmailModeDaily, chat, repository.ChatKindChannel, db.FromString("general"),
					types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&alice),
					db.FromString("ping <@"+daily.String()+">\nabout   the release"), types.NullIDV7{},
					now.Add(-time.Hour), int64(12)),
			)
		m.realtime.On("GetPresence", mock.Anything, []types.IDV7{online}).
			Return([]realtime.Presence{{User: online, Status: realtime.StatusOnline}}, nil).Once()

		names := func(nick string) users.Names { return users.Names{NickName: &nick} }
		recipient := usersMocks.NewUser(t)
		recipient.On("ID").Return(daily).Maybe()
		recipient.On("Locale").Return(i18n.DefaultLocale).Maybe()
		recipient.On("Email").Return("daily@check.test").Maybe()
		recipient.On("TimeZone").Return((*string)(nil)).Maybe()
		m.workHours.On("Location", mock.Anything, ws, (*string)(nil)).Return(time.UTC, nil).Once()
		recipient.On("GetNames", mock.Anything, mock.Anything, mock.Anything).Return(names("Dan"), nil).Maybe()
		author := usersMocks.NewUser(t)
		author.On("Email").Return("alice@check.test").Maybe()
		author.On("GetNames", mock.Anything, mock.Anything, mock.Anything).Return(names("Alice"), nil).Maybe()
		m.users.On("Get", mock.Anything, daily, mock.Anything).Return(recipient, nil)
		m.users.On("Get", mock.Anything, alice, mock.Anything).Return(author, nil)
		w := wsMocks.NewWorkspace(t)
		w.On("ID").Return(ws).Maybe()
		w.On("NullID").Return(types.NewNullIDV7FromIDV7(&ws)).Maybe()
		w.On("Name").Return("Acme").Maybe()
		m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()

		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			d := msg.Data
			return msg.Recipient == daily && strings.Contains(msg.Subject, "daily") &&
				d.Title == "12 unread messages" && len(d.Items) == 1 &&
				d.Items[0].Text == "Alice" && d.Items[0].Place == "#general" &&
				d.Items[0].Excerpt == "ping @Dan about the release" &&
				d.Items[0].At == now.Add(-time.Hour).UTC().Format("15:04") &&
				d.More == "+11 more messages"
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectExec("-- name: MarkChatEmailed").WithArgs(ws, daily, now, now).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectCommit()

		digests := testhelpers.WatchMetric(t, "bp_chats_emails_digests_sent_total", "mode", "daily")
		n, ran, err := i.SendEmails(t.Context(), now)
		require.NoError(t, err)
		assert.True(t, ran)
		assert.Equal(t, 1, n)
		digests(1)
	})
}
