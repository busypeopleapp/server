package exports_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Request(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)
	member, admin := types.NewIDV7Random(), types.NewIDV7Random()
	expectCheck := func(m mocks, known bool, recent int64) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectExportCheck ").
			WithArgs(ws.ID(), member, testhelpers.PgxMockAnyTime{}).
			WillReturnRows(pgxmock.NewRows([]string{"known", "recent"}).AddRow(known, recent))
	}
	expectNoPending := func(m mocks, requester types.IDV7) {
		m.write.ExpectQuery("-- name: SelectPendingWorkspaceExport ").WithArgs(ws.ID(), member, requester).
			WillReturnRows(pgxmock.NewRows(exportColumns))
	}

	t.Run("starts an export of the member's own data", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		expectCheck(m, true, 0)
		expectNoPending(m, member)
		m.write.ExpectQuery("-- name: InsertWorkspaceExport ").
			WithArgs(ws.ID(), "Test Workspace", "test-slug", member, member).
			WillReturnRows(exportRows(exportRow{id: id, workspace: ws.ID(), user: member, requestedBy: member, status: "pending"}))
		m.write.ExpectCommit()

		e, created, err := i.Request(
			t.Context(),
			exports.RequestParams{Workspace: ws.ID(), User: member, RequestedBy: member},
		)
		require.NoError(t, err)
		assert.True(t, created)
		assert.Equal(t, id, e.ID)
		assert.Equal(t, exports.StatusPending, e.Status)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("an instance admin's request is written to the admin log", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		expectCheck(m, true, 0)
		expectNoPending(m, admin)
		m.write.ExpectQuery("-- name: InsertWorkspaceExport ").
			WithArgs(ws.ID(), "Test Workspace", "test-slug", member, admin).
			WillReturnRows(exportRows(exportRow{id: types.NewIDV7Random(), workspace: ws.ID(), user: member, requestedBy: admin, status: "pending"}))
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return *p.Admin == admin && p.Action == repository.AdminLogActionRead &&
				p.SubjectType == repository.AdminLogSubjectTypeWorkspaceMembers
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()

		_, created, err := i.Request(
			t.Context(),
			exports.RequestParams{Workspace: ws.ID(), User: member, RequestedBy: admin},
		)
		require.NoError(t, err)
		assert.True(t, created)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("returns the pending export instead of starting another", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		expectCheck(m, true, 1)
		m.write.ExpectQuery("-- name: SelectPendingWorkspaceExport ").WithArgs(ws.ID(), member, member).
			WillReturnRows(exportRows(exportRow{id: id, workspace: ws.ID(), user: member, requestedBy: member, status: "pending"}))
		m.write.ExpectRollback()

		e, created, err := i.Request(
			t.Context(),
			exports.RequestParams{Workspace: ws.ID(), User: member, RequestedBy: member},
		)
		require.NoError(t, err)
		assert.False(t, created)
		assert.Equal(t, id, e.ID)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("one export an hour", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		expectCheck(m, true, 1)
		expectNoPending(m, member)
		m.write.ExpectRollback()

		_, _, err := i.Request(
			t.Context(),
			exports.RequestParams{Workspace: ws.ID(), User: member, RequestedBy: member},
		)
		require.ErrorIs(t, err, exports.ErrRateLimited)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("not a member", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(ws, nil).Once()
		expectCheck(m, false, 0)
		m.write.ExpectRollback()

		_, _, err := i.Request(t.Context(), exports.RequestParams{Workspace: ws.ID(), User: member, RequestedBy: admin})
		require.ErrorIs(t, err, exports.ErrNotMember)
	})

	t.Run("no such workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Get", mock.Anything, ws.ID()).Return(nil, workspaces.ErrNoSuchWorkspace).Once()

		_, _, err := i.Request(t.Context(), exports.RequestParams{Workspace: ws.ID(), User: member, RequestedBy: admin})
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})
}

func Test_Instance_List(t *testing.T) {
	i, m := getInstance(t)
	requester, ws := types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectWorkspaceExportsByRequester ").WithArgs(requester, int32(100)).
		WillReturnRows(exportRows(exportRow{id: types.NewIDV7Random(), workspace: ws, user: requester, requestedBy: requester, status: "failed", attempts: 3}))

	list, err := i.List(t.Context(), requester)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, exports.StatusFailed, list[0].Status)
	assert.Equal(t, 3, list[0].Attempts)
}

func Test_Instance_Open(t *testing.T) {
	requester, ws, storageID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	future, past := testNow.Add(time.Hour*24*365*10), testNow.Add(-time.Hour)
	ready := func(id types.IDV7, expires time.Time) exportRow {
		return exportRow{
			id: id, workspace: ws, user: requester, requestedBy: requester, status: "ready",
			storage: types.NewNullIDV7FromIDV7(&storageID), path: new("exports/a.zip"), size: new(int64(7)),
			readyAt: &testNow, expiresAt: &expires,
		}
	}

	t.Run("opens a ready archive of the requester", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "exports"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(root, "exports", "a.zip"), []byte("archive"), 0o600))
		m.read.ExpectQuery("-- name: SelectWorkspaceExport ").WithArgs(id).WillReturnRows(exportRows(ready(id, future)))
		m.storage.On("Driver", storageID).Return(localDriver(t, root), nil).Once()

		e, body, err := i.Open(t.Context(), id, requester)
		require.NoError(t, err)
		defer func() { _ = body.Close() }()
		data, err := io.ReadAll(body)
		require.NoError(t, err)
		assert.Equal(t, "archive", string(data))
		assert.Equal(t, "busypeople-acme-2026-12-08.zip", e.FileName())
	})

	t.Run("someone else's, expired or not ready is no such export", func(t *testing.T) {
		for name, row := range map[string]func(types.IDV7) exportRow{
			"someone else's": func(id types.IDV7) exportRow {
				r := ready(id, future)
				r.requestedBy = types.NewIDV7Random()
				return r
			},
			"expired": func(id types.IDV7) exportRow { return ready(id, past) },
			"pending": func(id types.IDV7) exportRow {
				return exportRow{id: id, workspace: ws, user: requester, requestedBy: requester, status: "pending"}
			},
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				id := types.NewIDV7Random()
				m.read.ExpectQuery("-- name: SelectWorkspaceExport ").WithArgs(id).WillReturnRows(exportRows(row(id)))

				_, _, err := i.Open(t.Context(), id, requester)
				require.ErrorIs(t, err, exports.ErrNoSuchExport)
			})
		}
	})

	t.Run("an unavailable storage", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectWorkspaceExport ").WithArgs(id).WillReturnRows(exportRows(ready(id, future)))
		m.storage.On("Driver", storageID).Return(nil, storage.ErrStorageUnavailable).Once()

		_, _, err := i.Open(t.Context(), id, requester)
		require.ErrorIs(t, err, exports.ErrUnavailable)
	})
}
