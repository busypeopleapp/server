package files_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// Quota enforcement is reached through Create, which is the only caller
// that matters: these cases pin down each branch of the check.
func Test_Instance_StorageQuota(t *testing.T) {
	t.Run("workspace without a quota has no limit", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.NotNil(t, got)
	})

	t.Run("a deleted quota assignment is treated as no limit", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		planID := types.NewIDV7Random()
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.plans.On("Get", mock.Anything, planID).Return(nil, plans.ErrNoSuchPlan).Once()
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.NotNil(t, got)
	})

	t.Run("a quota without a storage limit does not restrict", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		planID := types.NewIDV7Random()
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.plans.On("Get", mock.Anything, planID).
			Return(plans.PlanFromDB(&repository.Plan{}), nil).Once()
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.NotNil(t, got)
	})

	t.Run("staying within the limit is allowed", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		planID := types.NewIDV7Random()
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.plans.On("Get", mock.Anything, planID).Return(quotaWithStorage(4096), nil).Once()
		m.read.ExpectQuery("-- name: SumWorkspaceFileBytes").
			WithArgs(testWorkspaceID).
			WillReturnRows(pgxmock.NewRows([]string{"column_1"}).AddRow(int64(3000))).
			Times(1)
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.NotNil(t, got)
	})

	t.Run("landing exactly on the limit is allowed", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		planID := types.NewIDV7Random()
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		// 2048 used + 1024 announced == the 3072 limit.
		m.plans.On("Get", mock.Anything, planID).Return(quotaWithStorage(3072), nil).Once()
		m.read.ExpectQuery("-- name: SumWorkspaceFileBytes").
			WithArgs(testWorkspaceID).
			WillReturnRows(pgxmock.NewRows([]string{"column_1"}).AddRow(int64(2048))).
			Times(1)
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.NotNil(t, got)
	})

	t.Run("exceeding the limit by one byte is refused", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		planID := types.NewIDV7Random()
		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()
		m.plans.On("Get", mock.Anything, planID).Return(quotaWithStorage(3071), nil).Once()
		m.read.ExpectQuery("-- name: SumWorkspaceFileBytes").
			WithArgs(testWorkspaceID).
			WillReturnRows(pgxmock.NewRows([]string{"column_1"}).AddRow(int64(2048))).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.ErrorIs(t, err, files.ErrQuota)
		assert.Nil(t, got)
	})
}
