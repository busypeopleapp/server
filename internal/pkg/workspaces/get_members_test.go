package workspaces_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_GetMembers(t *testing.T) {
	wsID := types.NewIDV7Random()
	u1 := types.NewIDV7Random()
	u2 := types.NewIDV7Random()

	t.Run("empty input short-circuits to empty result with no DB hit", func(t *testing.T) {
		// No ExpectQuery: this assertion fails the test if the domain
		// hits the DB for an empty input.
		i, _ := getInstance(t)

		out, err := i.GetMembers(t.Context(), wsID, nil)
		require.NoError(t, err)
		assert.Empty(t, out)
	})

	t.Run("happy path returns one entry per matched id", func(t *testing.T) {
		i, m := getInstance(t)
		now := time.Now().UTC()

		m.read.ExpectQuery("-- name: SelectWorkspaceMembersByIDs").
			WithArgs(wsID, []types.IDV7{u1, u2}).
			WillReturnRows(
				m.read.NewRows(memberSingleColumns).
					AddRow(u1, "alice@example.com", pgtype.Text{}, false, now, now, true, nil, nil, repository.UserKindPerson,
						true, now, true,
						pgtype.Text{}, pgtype.Text{Valid: true, String: "Alice"},
						pgtype.Text{}, pgtype.Text{Valid: true, String: "Anderson"}, pgtype.Text{}, pgtype.Text{}, nil, nil).
					AddRow(u2, "bob@example.com", pgtype.Text{}, false, now, now, true, nil, nil, repository.UserKindPerson,
						false, now, false,
						pgtype.Text{}, pgtype.Text{Valid: true, String: "Bob"},
						pgtype.Text{}, pgtype.Text{Valid: true, String: "Brown"}, pgtype.Text{}, pgtype.Text{}, nil, nil),
			)

		out, err := i.GetMembers(t.Context(), wsID, []types.IDV7{u1, u2})
		require.NoError(t, err)
		require.Len(t, out, 2)
		assert.Equal(t, u1, out[0].UserID)
		assert.True(t, out[0].IsAdmin)
		assert.Equal(t, "Alice", out[0].FirstName)
		assert.Equal(t, u2, out[1].UserID)
		assert.False(t, out[1].IsAdmin)
	})

	t.Run("unknown ids silently dropped (returns subset)", func(t *testing.T) {
		// Two ids requested, only one is an active member: result has
		// length 1. The caller is responsible for diffing if it cares.
		i, m := getInstance(t)
		now := time.Now().UTC()

		m.read.ExpectQuery("-- name: SelectWorkspaceMembersByIDs").
			WithArgs(wsID, []types.IDV7{u1, u2}).
			WillReturnRows(
				m.read.NewRows(memberSingleColumns).
					AddRow(u1, "alice@example.com", pgtype.Text{}, false, now, now, true, nil, nil, repository.UserKindPerson,
						true, now, true,
						pgtype.Text{}, pgtype.Text{Valid: true, String: "Alice"},
						pgtype.Text{}, pgtype.Text{Valid: true, String: "Anderson"}, pgtype.Text{}, pgtype.Text{}, nil, nil),
			)

		out, err := i.GetMembers(t.Context(), wsID, []types.IDV7{u1, u2})
		require.NoError(t, err)
		require.Len(t, out, 1)
		assert.Equal(t, u1, out[0].UserID)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectWorkspaceMembersByIDs").
			WithArgs(wsID, []types.IDV7{u1}).
			WillReturnError(assert.AnError)

		_, err := i.GetMembers(t.Context(), wsID, []types.IDV7{u1})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
