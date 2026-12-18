package chats_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_UpdatePrefs_Mute(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	c := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	later := time.Now().Add(time.Hour).Truncate(time.Microsecond)

	cases := []struct {
		name      string
		params    chats.PrefsParams
		argMuted  pgtype.Bool
		argUntil  pgtype.Timestamptz
		rowMuted  bool
		rowUntil  pgtype.Timestamptz
		wantMuted bool
		wantUntil *time.Time
	}{
		{
			name:      "muted without an end lasts until turned back on",
			params:    chats.PrefsParams{Muted: new(true)},
			argMuted:  db.FromBool(true),
			rowMuted:  true,
			wantMuted: true,
		},
		{
			name:      "an end alone mutes until then",
			params:    chats.PrefsParams{MutedUntil: &later},
			argMuted:  db.FromBool(true),
			argUntil:  db.FromTime(later),
			rowMuted:  true,
			rowUntil:  db.FromTime(later),
			wantMuted: true,
			wantUntil: &later,
		},
		{
			name:     "unmuting",
			params:   chats.PrefsParams{Muted: new(false)},
			argMuted: db.FromBool(false),
		},
		{
			name:     "an expired mute reads as unmuted",
			params:   chats.PrefsParams{Hidden: new(true)},
			rowMuted: true,
			rowUntil: db.FromTime(time.Now().Add(-time.Minute)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			if tc.params.Hidden != nil && *tc.params.Hidden {
				// Hiding reads the chat: the default channel is never hidden.
				m.write.ExpectQuery("-- name: SelectChat :one").
					WithArgs(ws, c.id).
					WillReturnRows(c.countRows(m.write, 2))
			}
			m.write.ExpectQuery("-- name: UpdateChatMemberPrefs").
				WithArgs(pgxmock.AnyArg(), tc.argMuted, tc.argUntil, pgxmock.AnyArg(), ws, c.id, me).
				WillReturnRows(m.write.NewRows(memberColumns).AddRow(ws, c.id, me, repository.ChatMemberRoleMember,
					time.Now(), int64(0), repository.ChatNotifyAll, tc.rowUntil, false, false, tc.rowMuted))
			expectEvent(m, c, 3, chats.EventMemberUpdated)
			m.write.ExpectCommit()
			expectFlush(m, 1)

			out, err := i.UpdatePrefs(t.Context(), ws, c.id, chats.Actor{User: me}, tc.params)
			require.NoError(t, err)
			assert.Equal(t, tc.wantMuted, out.Muted)
			if tc.wantUntil == nil {
				assert.Nil(t, out.MutedUntil)
			} else {
				require.NotNil(t, out.MutedUntil)
				assert.True(t, tc.wantUntil.Equal(*out.MutedUntil))
			}
		})
	}
}

func TestInstance_ListBans(t *testing.T) {
	ws, admin, bob, banned := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	channel := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindChannel,
		visibility: repository.ChatVisibilityPublic}
	banColumns := []string{"workspace", "chat", "user", "banned_by", "created_at"}

	t.Run("a channel admin lists them", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, channel, admin, repository.ChatMemberRoleAdmin, 3)
		m.read.ExpectQuery("-- name: SelectChatBans").WithArgs(ws, channel.id, int32(0), int32(50)).
			WillReturnRows(m.read.NewRows(banColumns).
				AddRow(ws, channel.id, banned, types.NewNullIDV7FromIDV7(&admin), time.Now()))
		m.read.ExpectQuery("-- name: CountChatBans").WithArgs(ws, channel.id).
			WillReturnRows(m.read.NewRows([]string{"count"}).AddRow(int64(1)))

		list, total, err := i.ListBans(t.Context(), ws, channel.id, chats.Actor{User: admin}, 0, 50)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, list, 1)
		assert.Equal(t, banned, list[0].User)
		require.NotNil(t, list[0].BannedBy)
		assert.Equal(t, admin, *list[0].BannedBy)
	})

	t.Run("a workspace admin lists them without being a member", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, channel, admin, "", 3)
		m.read.ExpectQuery("-- name: SelectChatBans").WithArgs(ws, channel.id, int32(0), int32(50)).
			WillReturnRows(m.read.NewRows(banColumns))
		m.read.ExpectQuery("-- name: CountChatBans").WithArgs(ws, channel.id).
			WillReturnRows(m.read.NewRows([]string{"count"}).AddRow(int64(0)))

		list, total, err := i.ListBans(
			t.Context(),
			ws,
			channel.id,
			chats.Actor{User: admin, WorkspaceAdmin: true},
			0,
			50,
		)
		require.NoError(t, err)
		assert.Zero(t, total)
		assert.Empty(t, list)
	})

	t.Run("a plain member cannot", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m, channel, bob, repository.ChatMemberRoleMember, 3)

		_, _, err := i.ListBans(t.Context(), ws, channel.id, chats.Actor{User: bob}, 0, 50)
		require.ErrorIs(t, err, chats.ErrForbidden)
	})

	t.Run("only channels have bans", func(t *testing.T) {
		i, m := getInstance(t)
		group := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
			visibility: repository.ChatVisibilityClosed}
		expectGet(m, group, bob, repository.ChatMemberRoleMember, 3)

		_, _, err := i.ListBans(t.Context(), ws, group.id, chats.Actor{User: bob}, 0, 50)
		require.ErrorIs(t, err, chats.ErrNotEditable)
	})
}
