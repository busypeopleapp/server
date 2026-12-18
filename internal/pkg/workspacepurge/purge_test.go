package workspacepurge_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
)

func Test_Instance_PurgeOnce(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	before := now.Add(-30 * 24 * time.Hour)

	expectLock := func(m mocks, locked bool) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("workspaces.purge").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(locked))
	}

	t.Run("deletes the files, then the workspace, of each one due", func(t *testing.T) {
		i, m := getInstance(t)
		first, second := types.NewIDV7Random(), types.NewIDV7Random()

		expectLock(m, true)
		m.workspaces.On("PurgeBefore", mock.Anything, now).Return(before, nil).Once()
		m.write.ExpectQuery("-- name: SelectWorkspacesToPurge").WithArgs(before, int32(10)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(first).AddRow(second))
		m.files.On("DeleteWorkspaceFiles", mock.Anything, first).Return(3, nil).Once()
		m.write.ExpectExec("-- name: PurgeWorkspace").WithArgs(first, before).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		// The second one fails: it is left to the next run, the first
		// stays purged.
		m.files.On("DeleteWorkspaceFiles", mock.Anything, second).Return(1, assert.AnError).Once()
		m.write.ExpectCommit()

		n, err := i.PurgeOnce(t.Context(), now)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("a workspace restored since it was listed is not purged", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()

		expectLock(m, true)
		m.workspaces.On("PurgeBefore", mock.Anything, now).Return(before, nil).Once()
		m.write.ExpectQuery("-- name: SelectWorkspacesToPurge").WithArgs(before, int32(10)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(id))
		m.files.On("DeleteWorkspaceFiles", mock.Anything, id).Return(0, nil).Once()
		m.write.ExpectExec("-- name: PurgeWorkspace").WithArgs(id, before).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectCommit()

		n, err := i.PurgeOnce(t.Context(), now)
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("another server running the purge skips this run", func(t *testing.T) {
		i, m := getInstance(t)

		expectLock(m, false)
		m.write.ExpectRollback()

		n, err := i.PurgeOnce(t.Context(), now)
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("a failure to read the purge delay purges nothing", func(t *testing.T) {
		i, m := getInstance(t)

		expectLock(m, true)
		m.workspaces.On("PurgeBefore", mock.Anything, now).Return(time.Time{}, assert.AnError).Once()
		m.write.ExpectRollback()

		_, err := i.PurgeOnce(t.Context(), now)
		require.ErrorIs(t, err, assert.AnError)
	})
}
