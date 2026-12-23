package workspaces_test

import (
	"fmt"
	"strings"
	"testing"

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

func Test_Instance_Create(t *testing.T) {
	t.Run("happy path no slug no description", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		expectSlugsLike(mocks, "ying-shi")

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "ying-shi", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "ying-shi", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{Name: "影師"})
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, wsID, ws.ID())
		assert.Equal(t, "ying-shi", ws.Slug())
		assert.Empty(t, ws.Description())
	})

	t.Run("happy path no slug description", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		expectSlugsLike(mocks, "ying-shi")

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "ying-shi", db.FromString("this is a description"), false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "ying-shi", db.FromString("this is a description"), types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name:        "影師",
			Description: "this is a description",
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, wsID, ws.ID())
		assert.Equal(t, "ying-shi", ws.Slug())
		assert.Equal(t, "this is a description", ws.Description())
	})

	t.Run("happy path slug no description", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		require.NoError(t, err)
		assert.Equal(t, wsID, ws.ID())
		assert.Equal(t, "toto", ws.Slug())
		assert.Empty(t, ws.Description())
	})

	t.Run("happy path slug description with acting admin", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()
		admin := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", db.FromString("blehhh"), false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", db.FromString("blehhh"), types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, &admin)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name:        "影師",
			Description: "blehhh",
			Slug:        "toto",
			Admin:       &admin,
		})
		require.NoError(t, err)
		assert.Equal(t, wsID, ws.ID())
		assert.Equal(t, "toto", ws.Slug())
		assert.Equal(t, "blehhh", ws.Description())
	})

	t.Run("happy path with quota", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()
		planID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		mocks.write.ExpectExec("-- name: UpsertWorkspacePlan").
			WithArgs(wsID, types.NewNullIDV7FromIDV7(&planID)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
			Plan: types.NewNullIDV7FromIDV7(&planID),
		})
		require.NoError(t, err)
		assert.Equal(t, wsID, ws.ID())
		assert.Equal(t, types.NewNullIDV7FromIDV7(&planID), ws.Plan())
	})

	t.Run("empty name", func(t *testing.T) {
		i, _ := getInstance(t)

		ws, err := i.Create(t.Context(), workspaces.CreateParams{Slug: "toto"})
		assert.Nil(t, ws)
		require.Error(t, err)
		require.ErrorContains(
			t,
			err,
			fmt.Sprintf("workspace name must be between 1 and %d characters", workspaces.MaxNameLength),
		)
	})

	t.Run("generated slug incremented", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		expectSlugsLike(mocks, "ying-shi", "ying-shi", "ying-shi-2")

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "ying-shi-3", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "ying-shi-3", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{Name: "影師"})
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, "ying-shi-3", ws.Slug())
	})

	t.Run("failed to check if slug taken while generating", func(t *testing.T) {
		i, mocks := getInstance(t)

		mocks.read.ExpectQuery("-- name: SelectWorkspaceSlugsLike").WithArgs("ying-shi").WillReturnError(assert.AnError)

		ws, err := i.Create(t.Context(), workspaces.CreateParams{Name: "影師"})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("provided slug is too long", func(t *testing.T) {
		i, _ := getInstance(t)

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: strings.Repeat("a", workspaces.MaxSlugLength+1),
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, workspaces.ErrInvalidSlug)
	})

	t.Run("provided slug is invalid", func(t *testing.T) {
		i, _ := getInstance(t)

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "-coUc-lol",
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, workspaces.ErrInvalidSlug)
	})

	t.Run("provided slug is reserved", func(t *testing.T) {
		for _, slug := range workspaces.ReservedSlugs {
			i, _ := getInstance(t)

			ws, err := i.Create(t.Context(), workspaces.CreateParams{Name: "影師", Slug: slug})
			assert.Nil(t, ws)
			require.ErrorIs(t, err, workspaces.ErrInvalidSlug)
		}
	})

	t.Run("provided slug is already taken", func(t *testing.T) {
		i, mocks := getInstance(t)

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnError(testhelpers.ViolationErr())
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, workspaces.ErrUsedSlug)
	})

	t.Run("db creation error", func(t *testing.T) {
		i, mocks := getInstance(t)

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnError(assert.AnError)
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("quota upsert error", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()
		planID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		mocks.write.ExpectExec("-- name: UpsertWorkspacePlan").
			WithArgs(wsID, types.NewNullIDV7FromIDV7(&planID)).
			WillReturnError(assert.AnError)
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
			Plan: types.NewNullIDV7FromIDV7(&planID),
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("broker publish error rolls back", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		mocks.broker.On("Publish",
			t.Context(), broker.ChannelNormal, mock.Anything, mock.Anything,
		).Return(types.IDV7{}, assert.AnError).Once()
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to publish workspace created message")
	})

	t.Run("admin log error rolls back", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		mocks.adminLogs.On("Create",
			t.Context(), mock.Anything, mock.Anything,
		).Return(nil, assert.AnError).Once()
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to create admin log entry")
	})

	t.Run("commit error is reported", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit().WillReturnError(assert.AnError)
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		assert.Nil(t, ws)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to commit transaction")
	})

	t.Run("reuses caller-provided transaction without committing", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		tx, err := mocks.write.Begin(t.Context())
		require.NoError(t, err)

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		}, tx)
		require.NoError(t, err)
		assert.NotNil(t, ws)

		require.NoError(t, tx.Commit(t.Context()))
	})

	t.Run("no storage forwards through to InsertWorkspace", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, true, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{Name: "影師", Slug: "toto", NoStorage: true})
		require.NoError(t, err)
		assert.False(t, ws.Storage().Valid)
	})

	t.Run("explicit storage forwards through to InsertWorkspace", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()
		storageID := types.NewIDV7Random()
		nullStorage := types.NewNullIDV7FromIDV7(&storageID)

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, nullStorage, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, nullStorage, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name:    "影師",
			Slug:    "toto",
			Storage: nullStorage,
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
		// The returned row carries the explicit storage we passed.
		assert.Equal(t, nullStorage, ws.Storage())
	})

	t.Run("nil storage falls back to default at SQL layer", func(t *testing.T) {
		// We pass a zero NullIDV7 ({Valid: false}) and the COALESCE in
		// InsertWorkspace looks up the instance default storage at the
		// SQL layer. From the Go side the only observable effect is the
		// row that comes back: the returned Storage reflects whatever the
		// SQL ended up persisting (here: the default storage id).
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()
		defaultStorageID := types.NewIDV7Random()
		defaultStorage := types.NewNullIDV7FromIDV7(&defaultStorageID)

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, defaultStorage, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, defaultStorage, ws.Storage())
	})

	t.Run("nil storage with no default returns workspace with no storage", func(t *testing.T) {
		i, mocks := getInstance(t)
		wsID := types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(wsID, "影師", "toto", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceCreated(t, mocks, wsID)
		expectAdminLogWorkspaceCreated(t, mocks, wsID, nil)
		mocks.write.ExpectCommit()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name: "影師",
			Slug: "toto",
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.False(t, ws.Storage().Valid)
	})

	t.Run("invalid storage id surfaces ErrInvalidStorage", func(t *testing.T) {
		// Postgres rejects the insert with an FK violation; we map that
		// to the public ErrInvalidStorage so REST layers can return a
		// clean 422 instead of a generic db.ErrDB.
		i, mocks := getInstance(t)
		bogusID := types.NewIDV7Random()
		bogusStorage := types.NewNullIDV7FromIDV7(&bogusID)

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: InsertWorkspace").
			WithArgs("影師", "toto", pgtype.Text{}, false, bogusStorage, pgtype.Text{}).
			WillReturnError(testhelpers.FKViolationErr())
		mocks.write.ExpectRollback()

		ws, err := i.Create(t.Context(), workspaces.CreateParams{
			Name:    "影師",
			Slug:    "toto",
			Storage: bogusStorage,
		})
		require.ErrorIs(t, err, workspaces.ErrInvalidStorage)
		assert.Nil(t, ws)
	})
}

func expectBrokerWorkspaceCreated(t testing.TB, m mocks, wsID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspaceCreated) bool {
			return msg.WorkspaceID == wsID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogWorkspaceCreated(
	t testing.TB,
	m mocks,
	wsID types.IDV7,
	admin *types.IDV7,
) {
	t.Helper()
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionCreate ||
				p.SubjectType != repository.AdminLogSubjectTypeWorkspace ||
				p.SubjectID != wsID.String() {
				return false
			}
			if admin == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *admin
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}
