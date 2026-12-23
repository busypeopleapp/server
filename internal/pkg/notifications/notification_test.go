package notifications_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Notify(t *testing.T) {
	ws, actor, alice, bob := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	data := json.RawMessage(`{"document":"d"}`)

	t.Run("a refreshed key updates the notification, unread, and tells live", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpsertNotifications").
			WithArgs(ws, "document.approval", []byte(data), "k", types.NewNullIDV7FromIDV7(&actor), []types.IDV7{alice}).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user"}).AddRow(types.NewIDV7Random(), alice))
		m.broker.On("Publish", mock.Anything, broker.ChannelNotifications,
			mock.MatchedBy(func(msg *messages.NotificationCreated) bool {
				return len(msg.Recipients) == 1 && msg.Recipients[0] == alice && msg.Kind == "document.approval"
			}), mock.Anything, mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)

		notified, err := i.Notify(t.Context(), tx, notifications.NotifyParams{
			Workspace: ws, Users: []types.IDV7{alice}, Kind: "document.approval", Data: data, Key: "k",
			Actor: &actor, Refresh: true,
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{alice}, notified)
	})

	t.Run("notifies the users but the actor, and tells them live", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertNotifications").
			WithArgs(ws, "document.mention", []byte(data), db.FromString("k"), types.NewNullIDV7FromIDV7(&actor),
				pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user"}).AddRow(types.NewIDV7Random(), alice))
		m.broker.On("Publish", mock.Anything, broker.ChannelNotifications,
			mock.MatchedBy(func(msg *messages.NotificationCreated) bool {
				return msg.WorkspaceID == ws && len(msg.Recipients) == 1 && msg.Recipients[0] == alice &&
					msg.Kind == "document.mention"
			}), mock.Anything, mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)

		created := testhelpers.WatchMetric(
			t,
			"bp_notifications_notifications_created_total",
			"kind",
			"document.mention",
		)
		// Bob was already notified under the key: only Alice is.
		notified, err := i.Notify(t.Context(), tx, notifications.NotifyParams{
			Workspace: ws, Users: []types.IDV7{alice, actor, bob, alice}, Kind: "document.mention",
			Data: data, Key: "k", Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{alice}, notified)
		created(1)
	})

	t.Run("nobody to tell", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)

		notified, err := i.Notify(t.Context(), tx, notifications.NotifyParams{
			Workspace: ws, Users: []types.IDV7{actor}, Kind: "document.mention", Actor: &actor,
		})
		require.NoError(t, err)
		assert.Empty(t, notified)
	})
}

func Test_Instance_Inbox(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("lists newest first, with the total", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectNotifications").WithArgs(user, ws, true, int32(0), int32(20)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "workspace", "user", "kind", "data", "dedupe_key", "actor",
				"created_at", "read_at", "emailed_at", "full_count"}).
				AddRow(id, ws, user, "document.mention", []byte(`{}`), pgtype.Text{}, types.NullIDV7{},
					time.Now(), pgtype.Timestamptz{}, pgtype.Timestamptz{}, int64(3)))

		list, total, err := i.List(t.Context(), notifications.ListParams{
			Workspace: ws, User: user, UnreadOnly: true, Limit: 20,
		})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, id, list[0].ID)
		assert.Nil(t, list[0].ReadAt)
		assert.Equal(t, int64(3), total)
	})

	t.Run("counts the unread ones", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: CountUnreadNotifications").WithArgs(user, ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(2)))

		n, err := i.UnreadCount(t.Context(), ws, user)
		require.NoError(t, err)
		assert.Equal(t, int64(2), n)
	})

	id := types.NewIDV7Random()
	expectMark := func(m *mocks, ids []types.IDV7, marked int64) {
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: MarkNotificationsRead").WithArgs(user, ws, ids).
			WillReturnResult(pgxmock.NewResult("UPDATE", marked))
	}
	expectPublish := func(m *mocks, ids []types.IDV7, err error) {
		m.broker.On("Publish", mock.Anything, broker.ChannelNotifications,
			&messages.NotificationsRead{WorkspaceID: ws, UserID: user, IDs: ids}, mock.Anything, mock.Anything,
		).Return(types.NewIDV7Random(), err).Once()
	}

	for name, ids := range map[string][]types.IDV7{"those given": {id}, "all when none are given": {}} {
		t.Run("marks "+name+" read, and tells it live", func(t *testing.T) {
			i, m := getInstance(t)
			expectMark(m, ids, 4)
			expectPublish(m, ids, nil)
			m.write.ExpectCommit()

			n, err := i.MarkRead(t.Context(), ws, user, ids)
			require.NoError(t, err)
			assert.Equal(t, int64(4), n)
			require.NoError(t, m.write.ExpectationsWereMet())
		})
	}

	t.Run("tells nothing when none were unread", func(t *testing.T) {
		i, m := getInstance(t)
		expectMark(m, []types.IDV7{}, 0)
		m.write.ExpectRollback()

		n, err := i.MarkRead(t.Context(), ws, user, nil)
		require.NoError(t, err)
		assert.Zero(t, n)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("marks nothing when it can't be told", func(t *testing.T) {
		i, m := getInstance(t)
		expectMark(m, []types.IDV7{id}, 1)
		expectPublish(m, []types.IDV7{id}, assert.AnError)
		m.write.ExpectRollback()

		_, err := i.MarkRead(t.Context(), ws, user, []types.IDV7{id})
		require.ErrorIs(t, err, assert.AnError)
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}
