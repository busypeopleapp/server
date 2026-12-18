package notifications_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var emailItemColumns = []string{
	"workspace", "user", "mode", "daily_time", "batched_per_day", "last_emailed_at", "id", "kind", "data", "actor",
	"created_at", "total",
}

// clock is a time of day.
func clock(hour, minute int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(hour*3600+minute*60) * 1_000_000, Valid: true}
}

// recipient is a member with a time zone.
func recipient(t *testing.T, id types.IDV7, zone string) *usersMocks.User {
	t.Helper()
	u := usersMocks.NewUser(t)
	u.On("ID").Return(id).Maybe()
	u.On("Locale").Return(i18n.DefaultLocale).Maybe()
	u.On("TimeZone").Return(&zone).Maybe()
	u.On("Email").Return("member@check.test").Maybe()
	u.On("GetNames", mock.Anything, mock.Anything).Return(users.Names{}, nil).Maybe()
	return u
}

func Test_Instance_SendEmails(t *testing.T) {
	// 15:00 UTC is 16:00 in Paris.
	now := time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC)

	t.Run("nothing when mailing is off", func(t *testing.T) {
		i, m := getInstance(t)
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		n, ran, err := i.SendEmails(t.Context(), now)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.False(t, ran)
	})

	t.Run("one email per member due", func(t *testing.T) {
		i, m := getInstance(t)
		i.RegisterDescriber("document.mention", func(_ context.Context, _ pgx.Tx, _ notifications.Notification,
			actor string, _ i18n.Locale,
		) (notifications.EmailLine, bool) {
			return notifications.EmailLine{
				Kind: mailing.ItemMention, Text: actor + " mentioned you in Specs", Subject: "Specs",
			}, true
		})
		ws, due, done, batched := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		ada := types.NewIDV7Random()
		author := usersMocks.NewUser(t)
		author.On("Email").Return("ada@check.test").Maybe()
		author.On("GetNames", mock.Anything, mock.Anything, mock.Anything).
			Return(users.Names{NickName: new("Ada")}, nil).Maybe()
		m.users.On("Get", mock.Anything, ada, mock.Anything).Return(author, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("notifications.emails").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		yesterday := db.FromTime(now.Add(-24 * time.Hour))
		m.write.ExpectQuery("-- name: SelectNotificationEmailItems").
			WithArgs(now.Add(-48*time.Hour), now.Add(-notifications.EmailBatchDelay), int32(10)).
			WillReturnRows(pgxmock.NewRows(emailItemColumns).
				// Daily at 08:00 in Paris, last emailed yesterday: due.
				AddRow(ws, due, repository.NotificationEmailModeDaily, clock(8, 0), int16(4), yesterday,
					types.NewIDV7Random(), "document.mention", []byte(`{}`), types.NewNullIDV7FromIDV7(&ada), now,
					int64(12)).
				// Daily at 06:00 UTC, emailed at 07:00 today: done for today.
				AddRow(ws, done, repository.NotificationEmailModeDaily, clock(6, 0), int16(4),
					db.FromTime(now.Add(-8*time.Hour)), types.NewIDV7Random(), "document.mention", []byte(`{}`),
					types.NullIDV7{}, now, int64(1)).
				// Batched, four a day, emailed an hour ago: six hours apart.
				AddRow(ws, batched, repository.NotificationEmailModeBatched, clock(8, 0), int16(4),
					db.FromTime(now.Add(-time.Hour)), types.NewIDV7Random(), "document.mention", []byte(`{}`),
					types.NullIDV7{}, now.Add(-time.Hour), int64(1)))
		m.users.On("Get", mock.Anything, due, mock.Anything).Return(recipient(t, due, "Europe/Paris"), nil).Once()
		m.users.On("Get", mock.Anything, done, mock.Anything).Return(recipient(t, done, "UTC"), nil).Once()
		w := wsMocks.NewWorkspace(t)
		w.On("ID").Return(ws).Maybe()
		w.On("NullID").Return(types.NewNullIDV7FromIDV7(&ws)).Maybe()
		w.On("Name").Return("Acme").Maybe()
		m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			d := msg.Data
			return msg.Recipient == due && strings.Contains(msg.Subject, "daily") &&
				d.Title == "12 unread notifications" && len(d.Items) == 1 &&
				d.Items[0].Text == "Ada mentioned you in Specs" && d.Items[0].Subject == "Specs" &&
				d.Items[0].At != "" && d.More == "+11 more notifications"
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectExec("-- name: MarkNotificationsEmailed").WithArgs(ws, due, now, now).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectCommit()

		digests := testhelpers.WatchMetric(t, "bp_notifications_notifications_digests_sent_total", "mode", "daily")
		n, ran, err := i.SendEmails(t.Context(), now)
		require.NoError(t, err)
		assert.True(t, ran)
		assert.Equal(t, 1, n)
		digests(1)
	})
}

func Test_Instance_EmailPrefs(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("daily at 08:00 until chosen", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectNotificationEmailPrefs").WithArgs(ws, user).WillReturnError(pgx.ErrNoRows)
		prefs, err := i.GetEmailPrefs(t.Context(), ws, user)
		require.NoError(t, err)
		assert.Equal(t, notifications.DefaultEmailPrefs, prefs)
	})

	t.Run("refuses a time not as HH:MM, and more than 24 emails a day", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, p := range []notifications.EmailPrefs{
			{Mode: repository.NotificationEmailModeDaily, DailyTime: "8h", BatchedPerDay: 4},
			{Mode: repository.NotificationEmailModeBatched, DailyTime: "08:00", BatchedPerDay: 25},
			{Mode: "hourly", DailyTime: "08:00", BatchedPerDay: 4},
		} {
			_, err := i.SetEmailPrefs(t.Context(), ws, user, p)
			require.ErrorIs(t, err, notifications.ErrInvalidEmailPrefs)
		}
	})

	t.Run("stores what is chosen", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: UpsertNotificationEmailPrefs").
			WithArgs(ws, repository.NotificationEmailModeBatched, clock(18, 30), int16(2), user).
			WillReturnRows(pgxmock.NewRows([]string{"workspace", "user", "mode", "daily_time", "batched_per_day",
				"last_emailed_at"}).AddRow(ws, user, repository.NotificationEmailModeBatched, clock(18, 30), int16(2),
				pgtype.Timestamptz{}))
		prefs, err := i.SetEmailPrefs(t.Context(), ws, user, notifications.EmailPrefs{
			Mode: repository.NotificationEmailModeBatched, DailyTime: "18:30", BatchedPerDay: 2,
		})
		require.NoError(t, err)
		assert.Equal(t, "18:30", prefs.DailyTime)
		assert.Equal(t, 2, prefs.BatchedPerDay)
	})
}
