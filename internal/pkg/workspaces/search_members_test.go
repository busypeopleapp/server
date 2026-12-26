package workspaces_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// memberColumns lists the columns produced by SearchWorkspaceMembers,
// in Scan order. sqlc emits the embedded `users` row first (per
// `sqlc.embed`) followed by the joined / coalesced fields. The list is
// brittle on schema changes by design — keep it co-located with the
// query so a column drift breaks the test loudly.
var memberColumns = []string{
	"id", "email", "password", "instance_admin", "created_at", "updated_at", "active", "locale", "time_zone", "kind",
	"is_admin", "added_on",
	"title", "first_name", "middle_name", "last_name", "nickname", "position", "picture", "picture_color",
	"full_count",
}

// memberRow assembles a row matching memberColumns. Defaults to a
// "John Doe / john@example.com / member / not admin" baseline; tests
// override the relevant fields by passing positional args via the
// builder's setters.
type memberRow struct {
	UserID  types.IDV7
	Email   string
	Active  bool
	IsAdmin bool
	First   string
	Last    string
}

func (r memberRow) addRow(rows *pgxmock.Rows, total int64) {
	now := time.Now().UTC()
	rows.AddRow(
		// users
		r.UserID, r.Email, pgtype.Text{}, false, now, now, r.Active, nil, nil, repository.UserKindPerson,
		// users_workspaces
		r.IsAdmin, now,
		// names
		pgtype.Text{},
		pgtype.Text{Valid: r.First != "", String: r.First},
		pgtype.Text{},
		pgtype.Text{Valid: r.Last != "", String: r.Last},
		pgtype.Text{},
		// position
		pgtype.Text{},
		// picture
		nil, nil,
		// pagination
		total,
	)
}

func Test_Instance_SearchMembers(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("happy path no filters returns paginated rows", func(t *testing.T) {
		i, m := getInstance(t)
		uid1 := types.NewIDV7Random()
		uid2 := types.NewIDV7Random()

		mockRows := m.read.NewRows(memberColumns)
		memberRow{
			UserID:  uid1,
			Email:   "alice@example.com",
			Active:  true,
			IsAdmin: true,
			First:   "Alice",
			Last:    "Anderson",
		}.addRow(
			mockRows,
			2,
		)
		memberRow{UserID: uid2, Email: "bob@example.com", Active: true, First: "Bob", Last: "Brown"}.addRow(mockRows, 2)

		m.read.ExpectQuery("-- name: SearchWorkspaceMembers").
			WithArgs(wsID, int32(20), int32(0), []string(nil), repository.NullUserKind{}, pgtype.Text{}, pgtype.Bool{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, false, []types.IDV7(nil), []string(nil), "name").
			WillReturnRows(mockRows)

		out, total, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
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

	t.Run("text is split into words, ranked when no order is given", func(t *testing.T) {
		i, m := getInstance(t)
		text := "  jul  c.rou "

		m.read.ExpectQuery("-- name: SearchWorkspaceMembers").
			WithArgs(wsID, int32(20), int32(0), []string{"jul", "c.rou"}, repository.NullUserKind{}, pgtype.Text{}, pgtype.Bool{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, false, []types.IDV7(nil), []string{"jul", `c\.rou`}, "name").
			WillReturnRows(m.read.NewRows(memberColumns))

		_, _, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
			Workspace: wsID,
			Text:      &text,
			Limit:     20,
		})
		require.NoError(t, err)
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("forwards text/email/admin filters to the query", func(t *testing.T) {
		// Each filter propagates through the typed pgtype wrappers. A
		// pgxmock argument mismatch fails the test, so this implicitly
		// pins the param mapping.
		i, m := getInstance(t)
		text := "ali"
		email := "alice@example.com"

		m.read.ExpectQuery("-- name: SearchWorkspaceMembers").
			WithArgs(
				wsID, int32(10), int32(5),
				[]string{"ali"},
				repository.NullUserKind{},
				db.FromString(email),
				db.FromBool(true),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, false, []types.IDV7(nil),
				[]string(nil), // An explicit order wins over the ranking.
				"joined",
			).
			WillReturnRows(m.read.NewRows(memberColumns))

		out, total, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
			Workspace: wsID,
			Text:      &text,
			Email:     &email,
			AdminOnly: true,
			Order:     workspaces.MembersOrderJoined,
			Limit:     10,
			Offset:    5,
		})
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Equal(t, int64(0), total)
	})

	t.Run("empty result returns total zero", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchWorkspaceMembers").
			WithArgs(wsID, int32(20), int32(0), []string(nil), repository.NullUserKind{}, pgtype.Text{}, pgtype.Bool{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, false, []types.IDV7(nil), []string(nil), "name").
			WillReturnRows(m.read.NewRows(memberColumns))

		out, total, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
			Workspace: wsID,
			Limit:     20,
		})
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Equal(t, int64(0), total)
	})

	t.Run("db error maps to ErrDB", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchWorkspaceMembers").
			WithArgs(wsID, int32(20), int32(0), []string(nil), repository.NullUserKind{}, pgtype.Text{}, pgtype.Bool{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, false, []types.IDV7(nil), []string(nil), "name").
			WillReturnError(assert.AnError)

		_, _, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
			Workspace: wsID,
			Limit:     20,
		})
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("exclusions are passed through", func(t *testing.T) {
		i, m := getInstance(t)
		group, project, chat, user := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		projectGroup := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SearchWorkspaceMembers").
			WithArgs(wsID, int32(20), int32(0), []string(nil), repository.NullUserKind{}, pgtype.Text{}, pgtype.Bool{},
				types.NewNullIDV7FromIDV7(&group), types.NewNullIDV7FromIDV7(&project),
				types.NewNullIDV7FromIDV7(&projectGroup),
				types.NewNullIDV7FromIDV7(&chat), false, []types.IDV7{user}, []string(nil), "name").
			WillReturnRows(m.read.NewRows(memberColumns))

		_, _, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
			Workspace: wsID, NotInGroup: &group, NotInProject: &project, NotInProjectGroup: &projectGroup,
			NotInChat: &chat,
			Exclude:   []types.IDV7{user}, Limit: 20,
		})
		require.NoError(t, err)
	})
}
