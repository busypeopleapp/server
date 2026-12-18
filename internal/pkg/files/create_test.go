package files_test

import (
	"strings"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func createParams() files.CreateParams {
	return files.CreateParams{
		Workspace:     testWorkspaceID,
		Uploader:      testUploaderID,
		Name:          "report.pdf",
		MimeType:      "application/pdf",
		DeclaredBytes: 1024,
	}
}

// expectAllowAll makes the media-type allowlist permissive.
func expectAllowAll(m mocks) {
	m.settings.On(
		"GetString", mock.Anything, settings.FilesCategory, settings.FilesAllowedMimeTypes,
	).Return("", nil).Maybe()
}

// expectMaxSize sets the instance upload ceiling.
func expectMaxSize(m mocks, size int64) {
	m.settings.On(
		"GetInt64", mock.Anything, settings.FilesCategory, settings.FilesMaxUploadSize,
	).Return(size, nil).Maybe()
}

func Test_Instance_Create(t *testing.T) {
	t.Run("happy path uses the instance default storage", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NullIDV7{}, types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).
			Return(testStorageID, m.driver, nil).Once()

		row := testDBFile()
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(row)).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.Equal(t, "report.pdf", got.Name())
		assert.False(t, got.IsReady())
		assert.Equal(t, int64(1024), got.DeclaredBytes())
	})

	t.Run("object path is sharded by the ids' trailing characters", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NullIDV7{}, types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).
			Return(testStorageID, m.driver, nil).Once()

		// The file id is server-generated: capture it from the first
		// argument, then check the path argument against it.
		fileID := &captureArg{}
		path := &captureArg{}
		args := anyArgs(12)
		args[0], args[7] = fileID, path

		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(args...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		_, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)

		id, ok := fileID.value.(types.IDV7)
		require.True(t, ok, "file id argument is a %T", fileID.value)
		shard := func(s string) string {
			n := len(s)
			return s[n-2:] + "/" + s[n-4:n-2] + "/" + s[n-6:n-4] + "/" + s
		}
		assert.Equal(t,
			"workspaces/"+shard(testWorkspaceID.String())+"/"+shard(id.String()),
			path.value,
		)
	})

	t.Run("empty name is refused", func(t *testing.T) {
		i, _ := getInstance(t)

		params := createParams()
		params.Name = "   "

		got, err := i.Create(t.Context(), params)
		require.ErrorIs(t, err, files.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("over-long name is refused", func(t *testing.T) {
		i, _ := getInstance(t)

		params := createParams()
		params.Name = strings.Repeat("a", 256)

		got, err := i.Create(t.Context(), params)
		require.ErrorIs(t, err, files.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("media type outside the allowlist is refused", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.On(
			"GetString", mock.Anything, settings.FilesCategory, settings.FilesAllowedMimeTypes,
		).Return("image/*", nil).Once()

		got, err := i.Create(t.Context(), createParams())
		require.ErrorIs(t, err, files.ErrUnsupportedMIME)
		assert.Nil(t, got)
	})

	t.Run("wildcard allowlist entry matches its tree", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.On(
			"GetString", mock.Anything, settings.FilesCategory, settings.FilesAllowedMimeTypes,
		).Return("image/*,application/pdf", nil).Once()
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NullIDV7{}, types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).
			Return(testStorageID, m.driver, nil).Once()
		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.NotNil(t, got)
	})

	t.Run("denied media type is refused whatever the allowlist says", func(t *testing.T) {
		i, m := getInstance(t)

		// An allowlist that would otherwise permit it.
		m.settings.On(
			"GetString", mock.Anything, settings.FilesCategory, settings.FilesAllowedMimeTypes,
		).Return("text/html", nil).Maybe()

		params := createParams()
		params.MimeType = "text/html"

		got, err := i.Create(t.Context(), params)
		require.ErrorIs(t, err, files.ErrUnsupportedMIME)
		assert.Nil(t, got)
	})

	t.Run("declared size past the ceiling is refused", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 512)

		got, err := i.Create(t.Context(), createParams())
		require.ErrorIs(t, err, files.ErrTooLarge)
		assert.Nil(t, got)
	})

	t.Run("quota refusal happens before any row is written", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		planID := types.NewIDV7Random()
		ws := testWorkspace(t, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&planID))
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil)
		m.storage.On("DefaultDriver", mock.Anything).
			Return(testStorageID, m.driver, nil).Once()

		limit := int64(2048)
		m.plans.On("Get", mock.Anything, planID).Return(quotaWithStorage(limit), nil).Once()

		m.read.ExpectQuery("-- name: SumWorkspaceFileBytes").
			WithArgs(testWorkspaceID).
			WillReturnRows(pgxmock.NewRows([]string{"column_1"}).AddRow(int64(2000))).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.ErrorIs(t, err, files.ErrQuota)
		assert.Nil(t, got)
	})

	t.Run("workspace storage is preferred over the default", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("Driver", testStorageID).Return(m.driver, nil).Once()

		m.write.ExpectQuery("-- name: InsertFile").
			WithArgs(anyArgs(12)...).
			WillReturnRows(fileRows(testDBFile())).
			Times(1)

		got, err := i.Create(t.Context(), createParams())
		require.NoError(t, err)
		assert.Equal(t, testStorageID, got.Storage())
	})

	t.Run("unavailable workspace storage does not silently fall back", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NewNullIDV7FromIDV7(&testStorageID), types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("Driver", testStorageID).
			Return(nil, storage.ErrStorageUnavailable).Once()

		got, err := i.Create(t.Context(), createParams())
		require.ErrorIs(t, err, files.ErrNoStorage)
		assert.Nil(t, got)
	})

	t.Run("instance without any storage is reported as such", func(t *testing.T) {
		i, m := getInstance(t)

		expectAllowAll(m)
		expectMaxSize(m, 1<<20)

		ws := testWorkspace(t, types.NullIDV7{}, types.NullIDV7{})
		m.workspaces.On("Get", mock.Anything, testWorkspaceID).Return(ws, nil).Once()
		m.storage.On("DefaultDriver", mock.Anything).
			Return(types.IDV7{}, nil, storage.ErrNoDefaultStorage).Once()

		got, err := i.Create(t.Context(), createParams())
		require.ErrorIs(t, err, files.ErrNoStorage)
		assert.Nil(t, got)
	})
}

// quotaWithStorage builds a quota carrying only a storage limit.
func quotaWithStorage(limit int64) *plans.Plan {
	return plans.PlanFromDB(&repository.Plan{Storage: db.FromInt8(limit)})
}
