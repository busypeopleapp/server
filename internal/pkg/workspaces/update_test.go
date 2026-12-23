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
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Update(t *testing.T) {
	wsDB := testhelpers.GetTestDBWorkspace(t)
	id := wsDB.ID

	t.Run("happy path update name", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
		assert.Equal(t, id, ws.ID())
	})

	t.Run("setting the state tells the workspace's sockets", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{
				WorkspaceState: repository.WorkspaceStateReadOnly, Valid: true,
			}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "read_only", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg messages.Message) bool {
			changed, ok := msg.(*messages.WorkspaceStateChanged)
			return ok && changed.WorkspaceID == id && changed.State == "read_only"
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		_, err := i.Update(t.Context(), id, workspaces.UpdateParams{State: new(repository.WorkspaceStateReadOnly)})
		require.NoError(t, err)
	})

	t.Run("an unknown state is rejected without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Update(t.Context(), id, workspaces.UpdateParams{State: new(repository.WorkspaceState("frozen"))})
		require.ErrorIs(t, err, workspaces.ErrInvalidState)
	})

	t.Run("an invalid slug is rejected without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, bad := range []string{"", "Bad Slug", "bad--slug", "-bad"} {
			_, err := i.Update(t.Context(), types.NewIDV7Random(), workspaces.UpdateParams{Slug: &bad})
			require.ErrorIs(t, err, workspaces.ErrInvalidSlug, bad)
		}
	})

	t.Run("a slug taken by another workspace is ErrUsedSlug", func(t *testing.T) {
		i, m := getInstance(t)
		taken := "taken"

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, db.FromString(taken), pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		_, err := i.Update(t.Context(), id, workspaces.UpdateParams{Slug: &taken})
		require.ErrorIs(t, err, workspaces.ErrUsedSlug)
	})

	t.Run("happy path update slug with acting admin", func(t *testing.T) {
		i, m := getInstance(t)
		admin := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, db.FromString("new-slug"), pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "new-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, &admin)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "new-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Slug:  new("new-slug"),
			Admin: &admin,
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
	})

	t.Run("happy path update description", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, db.FromString("New description"), repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", db.FromString("New description"), types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Description: new("New description"),
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
	})

	t.Run("happy path set quota", func(t *testing.T) {
		i, m := getInstance(t)

		planID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectPreviousPlan(m, id, nil)
		m.plans.On("Get", mock.Anything, planID, mock.Anything).Return(testPlan(planID, nil), nil).Once()
		m.write.ExpectExec("-- name: UpsertWorkspacePlan").
			WithArgs(id, types.NewNullIDV7FromIDV7(&planID)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectBrokerPlanChanged(t, m, id, func(msg *messages.WorkspacePlanChanged) bool {
			return !msg.Before.Planned && msg.After.Planned
		})
		m.plans.On("ForgetWorkspace", mock.Anything, id).Once()
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
			Plan: types.NewNullIDV7FromIDV7(&planID),
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
	})

	t.Run("happy path remove quota", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		previous := types.NewIDV7Random()
		expectPreviousPlan(m, id, &previous)
		m.plans.On("Get", mock.Anything, previous, mock.Anything).
			Return(testPlan(previous, []plans.Feature{"chats"}), nil).Once()
		m.write.ExpectExec("-- name: UpsertWorkspacePlan").
			WithArgs(id, types.NullIDV7{}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectBrokerPlanChanged(t, m, id, func(msg *messages.WorkspacePlanChanged) bool {
			return msg.Before.Planned && len(msg.Before.Features) == 1 && !msg.After.Planned
		})
		m.plans.On("ForgetWorkspace", mock.Anything, id).Once()
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			RemovePlan: true,
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
	})

	t.Run("quota upsert error rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		planID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectPreviousPlan(m, id, nil)
		m.plans.On("Get", mock.Anything, planID, mock.Anything).Return(testPlan(planID, nil), nil).Once()
		m.write.ExpectExec("-- name: UpsertWorkspacePlan").
			WithArgs(id, types.NewNullIDV7FromIDV7(&planID)).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Plan: types.NewNullIDV7FromIDV7(&planID),
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, ws)
	})

	t.Run("update db error rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update workspace")
		assert.Nil(t, ws)
	})

	t.Run("broker publish error rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		m.broker.On("Publish",
			t.Context(), broker.ChannelNormal, mock.Anything, mock.Anything,
		).Return(types.IDV7{}, assert.AnError).Once()
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to publish workspace updated message")
		assert.Nil(t, ws)
	})

	t.Run("admin log error rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		m.adminLogs.On("Create",
			t.Context(), mock.Anything, mock.Anything,
		).Return(nil, assert.AnError).Once()
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to create admin log entry")
		assert.Nil(t, ws)
	})

	t.Run("commit error is reported", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit().WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to commit transaction")
		assert.Nil(t, ws)
	})

	t.Run("re-fetch after update error", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id, true)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to get workspace after update")
		assert.Nil(t, ws)
	})

	t.Run("reuses caller-provided transaction without committing", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		// Get after update reuses the caller tx (write mock).
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.write, id)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()

		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name: new("New Name"),
		}, tx)
		require.NoError(t, err)
		assert.NotNil(t, ws)

		require.NoError(t, tx.Commit(t.Context()))
	})

	t.Run("storage assignment on workspace with no storage", func(t *testing.T) {
		// UpdateWorkspace returns the row with storage = NULL (the
		// column isn't touched there), so the handler proceeds to call
		// SetWorkspaceStorage. One row is affected, the assignment
		// sticks, and the rest of the transactional workflow runs.
		i, m := getInstance(t)
		storageID := types.NewIDV7Random()
		newStorage := types.NewNullIDV7FromIDV7(&storageID)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		m.write.ExpectExec("-- name: SetWorkspaceStorage").
			WithArgs(id, newStorage).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Storage: newStorage,
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
	})

	t.Run("storage assignment rejected when storage already set", func(t *testing.T) {
		// The row returned by UpdateWorkspace already carries a storage,
		// so the handler short-circuits with ErrStorageAlreadySet
		// without ever attempting SetWorkspaceStorage. The rest of the
		// transaction (broker, admin log, commit) is rolled back.
		i, m := getInstance(t)
		existingStorageID := types.NewIDV7Random()
		existingStorage := types.NewNullIDV7FromIDV7(&existingStorageID)
		newStorageID := types.NewIDV7Random()
		newStorage := types.NewNullIDV7FromIDV7(&newStorageID)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, existingStorage, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Storage: newStorage,
		})
		require.ErrorIs(t, err, workspaces.ErrStorageAlreadySet)
		assert.Nil(t, ws)
	})

	t.Run("storage assignment with invalid storage id surfaces ErrInvalidStorage", func(t *testing.T) {
		i, m := getInstance(t)
		bogusID := types.NewIDV7Random()
		bogusStorage := types.NewNullIDV7FromIDV7(&bogusID)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		m.write.ExpectExec("-- name: SetWorkspaceStorage").
			WithArgs(id, bogusStorage).
			WillReturnError(testhelpers.FKViolationErr())
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Storage: bogusStorage,
		})
		require.ErrorIs(t, err, workspaces.ErrInvalidStorage)
		assert.Nil(t, ws)
	})

	t.Run("zero rows on guarded set surfaces ErrStorageAlreadySet (concurrent writer)", func(t *testing.T) {
		// We confirmed the workspace had no storage when we read the
		// post-UpdateWorkspace row, so reaching SetWorkspaceStorage with
		// 0 rows can only mean a concurrent writer assigned a storage
		// in between. The handler returns the same public error as the
		// non-racy "already set" path.
		i, m := getInstance(t)
		storageID := types.NewIDV7Random()
		newStorage := types.NewNullIDV7FromIDV7(&storageID)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "Test Workspace", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		m.write.ExpectExec("-- name: SetWorkspaceStorage").
			WithArgs(id, newStorage).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0)).
			Times(1)
		m.write.ExpectRollback()

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Storage: newStorage,
		})
		require.ErrorIs(t, err, workspaces.ErrStorageAlreadySet)
		assert.Nil(t, ws)
	})

	t.Run("zero-value storage in params is ignored", func(t *testing.T) {
		// Sanity check: if Storage.Valid is false, the storage path is
		// skipped entirely — no SetWorkspaceStorage call, no extra DB
		// round trip — and the rest of Update behaves like the plain
		// name-only path.
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateWorkspace").
			WithArgs(id, db.FromString("New Name"), pgtype.Text{}, pgtype.Text{}, repository.NullWorkspaceState{}).
			WillReturnRows(
				m.write.NewRows([]string{"id", "name", "slug", "description", "storage", "deleted_at", "state", "external_id", "owner", "no_storage"}).
					AddRow(id, "New Name", "test-slug", pgtype.Text{}, types.NullIDV7{}, nil, "active", pgtype.Text{}, types.NullIDV7{}, false),
			)
		expectBrokerWorkspaceUpdated(t, m, id)
		expectAdminLogWorkspaceUpdated(t, m, id, nil)
		m.write.ExpectCommit()

		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:id:%s", id.String())).Return().Once()
		m.store.On("Delete", t.Context(), fmt.Sprintf("workspace:slug:%s", "test-slug")).Return().Once()
		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, id)

		ws, err := i.Update(t.Context(), id, workspaces.UpdateParams{
			Name:    new("New Name"),
			Storage: types.NullIDV7{},
		})
		require.NoError(t, err)
		require.NotNil(t, ws)
	})
}

func expectBrokerWorkspaceUpdated(t testing.TB, m mocks, wsID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspaceUpdated) bool {
			return msg.WorkspaceID == wsID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogWorkspaceUpdated(
	t testing.TB,
	m mocks,
	wsID types.IDV7,
	admin *types.IDV7,
) {
	t.Helper()
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionUpdate ||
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

// expectPreviousPlan expects the plan of a workspace to be read before it
// changes: `previous`, or none.
func expectPreviousPlan(m mocks, ws types.IDV7, previous *types.IDV7) {
	q := m.write.ExpectQuery("-- name: SelectWorkspacePlan").WithArgs(ws)
	if previous == nil {
		q.WillReturnError(db.ErrNoRows)
		return
	}
	q.WillReturnRows(m.write.NewRows([]string{"workspace", "plan", "set_on"}).
		AddRow(ws, types.NewNullIDV7FromIDV7(previous), time.Now()))
}

func expectBrokerPlanChanged(t testing.TB, m mocks, ws types.IDV7, check func(*messages.WorkspacePlanChanged) bool) {
	t.Helper()
	m.broker.On("Publish", t.Context(), broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspacePlanChanged) bool {
			return msg.WorkspaceID == ws && check(msg)
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func testPlan(id types.IDV7, features []plans.Feature) *plans.Plan {
	return plans.NewPlan(&repository.Plan{ID: id, Name: "plan"}, features, nil)
}
