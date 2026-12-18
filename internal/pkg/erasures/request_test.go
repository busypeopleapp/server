package erasures_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

var checkColumns = []string{"known", "admin", "other_admins", "other_members"}

func Test_Instance_Request(t *testing.T) {
	ws, member, admin := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	workspace := func(t *testing.T, owner types.NullIDV7) *wsMocks.Workspace {
		w := wsMocks.NewWorkspace(t)
		w.On("Owner").Return(owner).Maybe()
		return w
	}
	expectCheck := func(m mocks, known, isAdmin bool, otherAdmins, otherMembers int64) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectErasureCheck").WithArgs(member, ws).
			WillReturnRows(pgxmock.NewRows(checkColumns).AddRow(known, isAdmin, otherAdmins, otherMembers))
	}

	t.Run("the member erasing themself leaves at once", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws).Return(workspace(t, types.NullIDV7{}), nil).Once()
		expectCheck(m, true, false, 1, 3)
		m.write.ExpectExec("-- name: InsertWorkspaceErasure").
			WithArgs(ws, member, types.NewNullIDV7FromIDV7(&member)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.workspaces.On("RemoveMember", mock.Anything, ws, member, (*types.IDV7)(nil), mock.Anything).
			Return(nil).Once()
		m.write.ExpectCommit()

		require.NoError(t, i.Request(t.Context(), erasures.RequestParams{
			Workspace: ws, User: member, RequestedBy: member,
		}))
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("an instance admin's request is logged, and the owner is no longer one", func(t *testing.T) {
		i, m := getInstance(t)
		w := workspace(t, types.NewNullIDV7FromIDV7(&member))
		m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Once()
		expectCheck(m, true, true, 1, 3)
		m.write.ExpectExec("-- name: InsertWorkspaceErasure").
			WithArgs(ws, member, types.NewNullIDV7FromIDV7(&admin)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.workspaces.On("RemoveMember", mock.Anything, ws, member, &admin, mock.Anything).Return(nil).Once()
		m.workspaces.On("SetOwner", mock.Anything, w, types.NullIDV7{}, mock.Anything).Return(nil).Once()
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Admin != nil && *p.Admin == admin && p.SubjectID == ws.String() &&
				p.Metadata["user"] == member.String()
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()

		require.NoError(t, i.Request(t.Context(), erasures.RequestParams{
			Workspace: ws, User: member, RequestedBy: admin,
		}))
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("the last admin of a workspace with other members must name another first", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws).Return(workspace(t, types.NullIDV7{}), nil).Once()
		expectCheck(m, true, true, 0, 2)
		m.write.ExpectRollback()

		err := i.Request(t.Context(), erasures.RequestParams{Workspace: ws, User: member, RequestedBy: member})
		require.ErrorIs(t, err, erasures.ErrLastAdmin)
	})

	t.Run("the only member of a workspace can erase themself", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws).Return(workspace(t, types.NullIDV7{}), nil).Once()
		expectCheck(m, true, true, 0, 0)
		m.write.ExpectExec("-- name: InsertWorkspaceErasure").
			WithArgs(ws, member, types.NewNullIDV7FromIDV7(&member)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.workspaces.On("RemoveMember", mock.Anything, ws, member, (*types.IDV7)(nil), mock.Anything).
			Return(nil).Once()
		m.write.ExpectCommit()

		require.NoError(t, i.Request(t.Context(), erasures.RequestParams{
			Workspace: ws, User: member, RequestedBy: member,
		}))
	})

	t.Run("someone never a member is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws).Return(workspace(t, types.NullIDV7{}), nil).Once()
		expectCheck(m, false, false, 1, 3)
		m.write.ExpectRollback()

		err := i.Request(t.Context(), erasures.RequestParams{Workspace: ws, User: member, RequestedBy: admin})
		require.ErrorIs(t, err, erasures.ErrNotMember)
	})

	t.Run("an unknown workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws).Return(nil, workspaces.ErrNoSuchWorkspace).Once()

		err := i.Request(t.Context(), erasures.RequestParams{Workspace: ws, User: member, RequestedBy: admin})
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
		assert.NoError(t, m.write.ExpectationsWereMet())
	})
}
