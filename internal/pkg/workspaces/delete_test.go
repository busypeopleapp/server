package workspaces_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var workspaceRowColumns = []string{
	"id",
	"name",
	"slug",
	"description",
	"storage",
	"deleted_at",
	"state",
	"external_id",
	"owner",
	"no_storage",
}

func Test_Instance_Delete(t *testing.T) {
	id := testhelpers.GetTestDBWorkspace(t).ID
	admin := types.NewIDV7Random()

	t.Run("hides the workspace, publishes, logs and drops its caches", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SoftDeleteWorkspace").WithArgs(id).
			WillReturnRows(m.write.NewRows(workspaceRowColumns).
				AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, db.FromTime(time.Now()), "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		m.broker.On("Publish", t.Context(), broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.WorkspaceDeleted) bool { return msg.WorkspaceID == id }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectAdminLogWorkspace(t, m, id, repository.AdminLogActionDelete, &admin)
		m.write.ExpectCommit()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), "workspace:slug:test-slug").Return().Once()

		require.NoError(t, i.Delete(t.Context(), id, &admin))
	})

	t.Run("a workspace already deleted changes nothing", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SoftDeleteWorkspace").WithArgs(id).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectWorkspaceDeletedAt").WithArgs(id).
			WillReturnRows(m.write.NewRows([]string{"deleted_at"}).AddRow(db.FromTime(time.Now())))
		m.write.ExpectRollback()

		require.NoError(t, i.Delete(t.Context(), id, &admin))
	})

	t.Run("an unknown workspace is ErrNoSuchWorkspace", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SoftDeleteWorkspace").WithArgs(id).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectWorkspaceDeletedAt").WithArgs(id).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		require.ErrorIs(t, i.Delete(t.Context(), id, &admin), workspaces.ErrNoSuchWorkspace)
	})
}

func Test_Instance_Restore(t *testing.T) {
	id := testhelpers.GetTestDBWorkspace(t).ID
	admin := types.NewIDV7Random()

	expectPurgeDays := func(m mocks) {
		m.settings.On("GetUint16", mock.Anything, workspaces.SettingsCategory, workspaces.SettingsPurgeDays).
			Return(uint16(30), nil).Once()
	}

	t.Run("brings the workspace back, publishes, logs and drops its caches", func(t *testing.T) {
		i, m := getInstance(t)
		expectPurgeDays(m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: RestoreWorkspace").WithArgs(id, pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows(workspaceRowColumns).
				AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspace(t, m, id, repository.AdminLogActionUpdate, &admin)
		m.write.ExpectCommit()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), "workspace:slug:test-slug").Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Restore(t.Context(), id, &admin)
		require.NoError(t, err)
		assert.Equal(t, id, ws.ID())
		assert.Nil(t, ws.DeletedAt())
	})

	t.Run("a workspace in use changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectPurgeDays(m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: RestoreWorkspace").WithArgs(id, pgxmock.AnyArg()).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectWorkspaceDeletedAt").WithArgs(id).
			WillReturnRows(m.write.NewRows([]string{"deleted_at"}).AddRow(pgtype.Timestamptz{}))
		m.write.ExpectCommit()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Restore(t.Context(), id, &admin)
		require.NoError(t, err)
		assert.Equal(t, id, ws.ID())
	})

	t.Run("a workspace due for the purge is ErrRestoreTooLate", func(t *testing.T) {
		i, m := getInstance(t)
		expectPurgeDays(m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: RestoreWorkspace").WithArgs(id, pgxmock.AnyArg()).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectWorkspaceDeletedAt").WithArgs(id).
			WillReturnRows(m.write.NewRows([]string{"deleted_at"}).
				AddRow(db.FromTime(time.Now().Add(-40 * 24 * time.Hour))))
		m.write.ExpectRollback()

		_, err := i.Restore(t.Context(), id, &admin)
		require.ErrorIs(t, err, workspaces.ErrRestoreTooLate)
	})

	t.Run("an unknown or purged workspace is ErrNoSuchWorkspace", func(t *testing.T) {
		i, m := getInstance(t)
		expectPurgeDays(m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: RestoreWorkspace").WithArgs(id, pgxmock.AnyArg()).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectWorkspaceDeletedAt").WithArgs(id).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.Restore(t.Context(), id, &admin)
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})
}

func Test_Instance_PurgeBefore(t *testing.T) {
	i, m := getInstance(t)
	m.settings.On("GetUint16", mock.Anything, workspaces.SettingsCategory, workspaces.SettingsPurgeDays).
		Return(uint16(7), nil).Once()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	before, err := i.PurgeBefore(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, now.Add(-7*24*time.Hour), before)
}

func expectAdminLogWorkspace(
	t testing.TB,
	m mocks,
	wsID types.IDV7,
	action repository.AdminLogAction,
	admin *types.IDV7,
) {
	t.Helper()
	m.adminLogs.On("Create", t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == action &&
				p.SubjectType == repository.AdminLogSubjectTypeWorkspace &&
				p.SubjectID == wsID.String() &&
				p.Admin != nil && *p.Admin == *admin
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}
