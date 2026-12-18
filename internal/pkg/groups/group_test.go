package groups_test

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Create(t *testing.T) {
	ws, id, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	alice, bob := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("creates with members", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertGroup").
			WithArgs(ws, "Design", db.FromString("UI people"), types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(groupRow(id, ws, "Design"))
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{alice, bob}, mock.Anything).
			Return([]types.IDV7{alice, bob}, nil).Once()
		m.write.ExpectExec("-- name: InsertGroupMembers").WithArgs(id, []types.IDV7{alice, bob}).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))
		expectLog(m, id)
		m.write.ExpectCommit()
		expectGet(m.read, id, ws, 2)

		created := testhelpers.WatchMetric(t, "bp_groups_groups_created_total")
		g, err := i.Create(t.Context(), groups.CreateParams{
			Workspace: ws, Name: " Design ", Description: new("UI people"),
			Members: []types.IDV7{alice, bob, alice}, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(2), g.MembersCount)
		created(1)
	})

	t.Run("a used name is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertGroup").
			WithArgs(ws, "design", pgtype.Text{}, types.NullIDV7{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), groups.CreateParams{Workspace: ws, Name: "design"})
		require.ErrorIs(t, err, groups.ErrUsedName)
	})

	t.Run("members must be active members of the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertGroup").
			WithArgs(ws, "Design", pgtype.Text{}, types.NullIDV7{}).
			WillReturnRows(groupRow(id, ws, "Design"))
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{alice, bob}, mock.Anything).
			Return([]types.IDV7{alice}, nil).Once()
		m.write.ExpectRollback()

		_, err := i.Create(
			t.Context(),
			groups.CreateParams{Workspace: ws, Name: "Design", Members: []types.IDV7{alice, bob}},
		)
		require.ErrorIs(t, err, groups.ErrInvalidMembers)
	})

	t.Run("names are required", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Create(t.Context(), groups.CreateParams{Workspace: ws, Name: "  "})
		require.ErrorIs(t, err, groups.ErrInvalidName)
	})
}

func Test_Instance_Update(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an empty description clears it", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateGroup").
			WithArgs(id, ws, pgtype.Text{}, true, pgtype.Text{}).
			WillReturnRows(groupRow(id, ws, "Design"))
		expectLog(m, id)
		m.write.ExpectCommit()
		expectGet(m.read, id, ws, 0)

		_, err := i.Update(t.Context(), ws, id, groups.UpdateParams{Description: new("")})
		require.NoError(t, err)
	})

	t.Run("unknown group", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateGroup").
			WithArgs(id, ws, db.FromString("Ops"), false, pgtype.Text{}).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.Update(t.Context(), ws, id, groups.UpdateParams{Name: new("Ops")})
		require.ErrorIs(t, err, groups.ErrNoSuchGroup)
	})
}

func Test_Instance_Delete(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("deletes", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteGroup").WithArgs(id, ws).WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectLog(m, id)
		m.write.ExpectCommit()

		deleted := testhelpers.WatchMetric(t, "bp_groups_groups_deleted_total")
		require.NoError(t, i.Delete(t.Context(), ws, id, nil))
		deleted(1)
	})

	t.Run("unknown group", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteGroup").WithArgs(id, ws).WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectRollback()

		require.ErrorIs(t, i.Delete(t.Context(), ws, id, nil), groups.ErrNoSuchGroup)
	})
}

func Test_Instance_Members(t *testing.T) {
	ws, id, user := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("adds members", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m.read, id, ws, 0)
		m.write.ExpectBegin()
		m.workspaces.On("ActiveMembersIn", mock.Anything, ws, []types.IDV7{user}, mock.Anything).
			Return([]types.IDV7{user}, nil).Once()
		m.write.ExpectExec("-- name: InsertGroupMembers").WithArgs(id, []types.IDV7{user}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectLog(m, id)
		m.write.ExpectCommit()

		require.NoError(t, i.AddMembers(t.Context(), ws, id, []types.IDV7{user}, nil))
	})

	t.Run("removing a non-member logs nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectGet(m.read, id, ws, 0)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteGroupMember").WithArgs(id, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectCommit()

		require.NoError(t, i.RemoveMember(t.Context(), ws, id, user, nil))
	})

	t.Run("a group of another workspace is unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectGroup :one").WithArgs(id, ws).WillReturnError(pgx.ErrNoRows)

		_, _, err := i.Members(t.Context(), ws, id, 20, 0)
		require.ErrorIs(t, err, groups.ErrNoSuchGroup)
	})

	t.Run("a user's groups", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectUserGroupIDs").WithArgs(user, ws).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))

		ids, err := i.UserGroups(t.Context(), ws, user)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{id}, ids)
	})
}
