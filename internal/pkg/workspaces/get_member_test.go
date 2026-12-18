package workspaces_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// memberSingleColumns matches scan order of SelectWorkspaceMember
// (sqlc.embed(u) first, then membership fields, then COALESCEd names —
// no full_count for the single-row query). Shared with the batch
// test in `get_members_test.go` since SelectWorkspaceMembersByIDs
// projects the same shape. Brittle on schema drift by design — keep
// co-located with the SQL.
var memberSingleColumns = []string{
	"id", "email", "password", "instance_admin", "created_at", "updated_at", "active", "locale", "time_zone", "kind",
	"is_admin", "added_on", "member_active",
	"title", "first_name", "middle_name", "last_name", "nickname", "position", "picture", "picture_color",
}

func Test_Instance_GetMember(t *testing.T) {
	wsID := types.NewIDV7Random()
	uid := types.NewIDV7Random()

	t.Run("happy path returns hydrated member", func(t *testing.T) {
		i, m := getInstance(t)
		now := time.Now().UTC()

		m.read.ExpectQuery("-- name: SelectWorkspaceMember").
			WithArgs(uid, wsID).
			WillReturnRows(
				m.read.NewRows(memberSingleColumns).
					AddRow(uid, "alice@example.com", pgtype.Text{}, false, now, now, true, nil,
						pgtype.Text{Valid: true, String: "Europe/Paris"},
						repository.UserKindPerson,
						true, now, true,
						pgtype.Text{Valid: true, String: "Dr"},
						pgtype.Text{Valid: true, String: "Alice"},
						pgtype.Text{},
						pgtype.Text{Valid: true, String: "Anderson"},
						pgtype.Text{},
						pgtype.Text{Valid: true, String: "Designer"}, nil, nil,
					),
			)

		out, err := i.GetMember(t.Context(), wsID, uid)
		require.NoError(t, err)
		assert.Equal(t, uid, out.UserID)
		assert.Equal(t, "alice@example.com", out.Email)
		assert.True(t, out.IsAdmin)
		assert.Equal(t, "Dr", out.Title)
		assert.Equal(t, "Alice", out.FirstName)
		assert.Equal(t, "Anderson", out.LastName)
		assert.Equal(t, new("Europe/Paris"), out.TimeZone)
	})

	t.Run("not a member maps to ErrNotMember", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectWorkspaceMember").
			WithArgs(uid, wsID).
			WillReturnError(db.ErrNoRows)

		_, err := i.GetMember(t.Context(), wsID, uid)
		require.ErrorIs(t, err, workspaces.ErrNotMember)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectWorkspaceMember").
			WithArgs(uid, wsID).
			WillReturnError(assert.AnError)

		_, err := i.GetMember(t.Context(), wsID, uid)
		require.ErrorIs(t, err, db.ErrDB)
	})
}
