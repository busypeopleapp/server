package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// projectMemberColumns lists the columns produced by SearchProjectMembers,
// in Scan order. sqlc emits the embedded `users` row first (per
// `sqlc.embed`) followed by the joined / coalesced fields. Brittle on
// schema changes by design — keep co-located with the query so column
// drift breaks the test loudly.
var projectMemberColumns = []string{
	"id", "email", "password", "instance_admin", "created_at", "updated_at", "active", "locale", "time_zone", "kind",
	"is_admin", "added_on", "direct", "direct_admin", "group_member", "group_admin",
	"title", "first_name", "middle_name", "last_name", "nickname", "position", "picture", "picture_color",
	"full_count",
}

type projectMemberRow struct {
	UserID  types.IDV7
	Email   string
	Active  bool
	IsAdmin bool
	First   string
	Last    string
}

func (r projectMemberRow) addRow(rows *pgxmock.Rows, total int64) {
	now := time.Now().UTC()
	rows.AddRow(
		// users
		r.UserID, r.Email, pgtype.Text{}, false, now, now, r.Active, nil, nil, repository.UserKindPerson,
		// projects_members
		r.IsAdmin, now, true, r.IsAdmin, false, false,
		// names
		pgtype.Text{},
		pgtype.Text{Valid: r.First != "", String: r.First},
		pgtype.Text{},
		pgtype.Text{Valid: r.Last != "", String: r.Last},
		pgtype.Text{},
		// position
		db.FromString("Designer"),
		// picture
		nil, nil,
		// pagination
		total,
	)
}

func Test_Instance_SearchMembers(t *testing.T) {
	pid := types.NewIDV7Random()
	wsID := types.NewIDV7Random()

	t.Run("happy path no filters returns paginated rows", func(t *testing.T) {
		i, m := getInstance(t)
		uid1 := types.NewIDV7Random()
		uid2 := types.NewIDV7Random()

		mockRows := m.read.NewRows(projectMemberColumns)
		projectMemberRow{
			UserID:  uid1,
			Email:   "alice@example.com",
			Active:  true,
			IsAdmin: true,
			First:   "Alice",
			Last:    "Anderson",
		}.addRow(mockRows, 2)
		projectMemberRow{
			UserID: uid2,
			Email:  "bob@example.com",
			Active: true,
			First:  "Bob",
			Last:   "Brown",
		}.addRow(mockRows, 2)

		m.read.ExpectQuery("-- name: SearchProjectMembers").
			WithArgs(pid, int32(20), int32(0), wsID, []string(nil), pgtype.Text{}, pgtype.Bool{}, []types.IDV7(nil), pgtype.Text{}, []string(nil)).
			WillReturnRows(mockRows)

		out, total, err := i.SearchMembers(t.Context(), projects.SearchMembersParams{
			Project:   pid,
			Workspace: wsID,
			Limit:     20,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(2), total)
		require.Len(t, out, 2)
		assert.Equal(t, uid1, out[0].UserID)
		assert.Equal(t, "Alice", out[0].FirstName)
		assert.Equal(t, "Anderson", out[0].LastName)
		assert.True(t, out[0].IsAdmin)
		assert.Equal(t, "Bob", out[1].FirstName)
		assert.False(t, out[1].IsAdmin)
	})

	t.Run("forwards text/email/admin/user filters to the query", func(t *testing.T) {
		i, m := getInstance(t)
		text := "ali"
		email := "alice@example.com"
		userID := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SearchProjectMembers").
			WithArgs(
				pid, int32(10), int32(5),
				wsID,
				[]string{"ali"},
				db.FromString(email),
				db.FromBool(true),
				[]types.IDV7{userID},
				pgtype.Text{},
				[]string{"ali"},
			).
			WillReturnRows(m.read.NewRows(projectMemberColumns))

		out, total, err := i.SearchMembers(t.Context(), projects.SearchMembersParams{
			Project:   pid,
			Workspace: wsID,
			Text:      &text,
			Email:     &email,
			Users:     []types.IDV7{userID},
			AdminOnly: true,
			Limit:     10,
			Offset:    5,
		})
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Equal(t, int64(0), total)
	})

	t.Run("empty result returns total zero", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchProjectMembers").
			WithArgs(pid, int32(20), int32(0), wsID, []string(nil), pgtype.Text{}, pgtype.Bool{}, []types.IDV7(nil), pgtype.Text{}, []string(nil)).
			WillReturnRows(m.read.NewRows(projectMemberColumns))

		out, total, err := i.SearchMembers(t.Context(), projects.SearchMembersParams{
			Project:   pid,
			Workspace: wsID,
			Limit:     20,
		})
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Equal(t, int64(0), total)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchProjectMembers").
			WithArgs(pid, int32(20), int32(0), wsID, []string(nil), pgtype.Text{}, pgtype.Bool{}, []types.IDV7(nil), pgtype.Text{}, []string(nil)).
			WillReturnError(assert.AnError)

		_, _, err := i.SearchMembers(t.Context(), projects.SearchMembersParams{
			Project:   pid,
			Workspace: wsID,
			Limit:     20,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
