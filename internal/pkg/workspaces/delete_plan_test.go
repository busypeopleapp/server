package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_DeletePlan(t *testing.T) {
	plan, admin := types.NewIDV7Random(), types.NewIDV7Random()
	expectLock := func(m mocks) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockPlan").WithArgs(plan).
			WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(plan))
		m.plans.On("Get", mock.Anything, plan, mock.Anything).
			Return(testPlan(plan, []plans.Feature{"chats"}), nil).Once()
	}
	expectTaken := func(m mocks, workspaces ...types.IDV7) {
		rows := m.write.NewRows([]string{"id", "slug"})
		for _, ws := range workspaces {
			rows.AddRow(ws, "slug-"+ws.String())
		}
		m.write.ExpectQuery("-- name: TakePlanOffWorkspaces").WithArgs(plan).WillReturnRows(rows)
	}
	expectTold := func(t *testing.T, m mocks, ws types.IDV7) {
		expectBrokerPlanChanged(t, m, ws, func(msg *messages.WorkspacePlanChanged) bool {
			return msg.Before.Planned && len(msg.Before.Features) == 1 && !msg.After.Planned
		})
		expectBrokerWorkspaceUpdated(t, m, ws)
		expectAdminLogWorkspaceUpdated(t, m, ws, &admin)
	}

	t.Run("a plan in use is taken off its workspaces", func(t *testing.T) {
		i, m := getInstance(t)
		expectLock(m)
		used := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
		expectTaken(m, used...)
		for _, ws := range used {
			expectTold(t, m, ws)
			m.store.On("Delete", t.Context(), "workspace:id:"+ws.String()).Return().Once()
			m.store.On("Delete", t.Context(), "workspace:slug:slug-"+ws.String()).Return().Once()
			m.plans.On("ForgetWorkspace", mock.Anything, ws).Once()
		}
		m.plans.On("Delete", mock.Anything, plan, mock.Anything).Return(nil).Once()
		m.write.ExpectCommit()
		m.plans.On("Forget", mock.Anything, plan).Once()

		require.NoError(t, i.DeletePlan(t.Context(), plan, &admin))
	})

	t.Run("a plan no workspace has", func(t *testing.T) {
		i, m := getInstance(t)
		expectLock(m)
		expectTaken(m)
		m.plans.On("Delete", mock.Anything, plan, mock.Anything).Return(nil).Once()
		m.write.ExpectCommit()
		m.plans.On("Forget", mock.Anything, plan).Once()

		require.NoError(t, i.DeletePlan(t.Context(), plan, &admin))
	})

	t.Run("no such plan", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockPlan").WithArgs(plan).WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		require.NoError(t, i.DeletePlan(t.Context(), plan, &admin))
	})

	t.Run("a failed deletion leaves the plan on its workspaces", func(t *testing.T) {
		i, m := getInstance(t)
		expectLock(m)
		ws := types.NewIDV7Random()
		expectTaken(m, ws)
		expectTold(t, m, ws)
		m.plans.On("Delete", mock.Anything, plan, mock.Anything).Return(assert.AnError).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeletePlan(t.Context(), plan, &admin), assert.AnError)
	})
}

func Test_DeletePlan_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, deletedAtMigration)
	q := repository.New(tx)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	plan, other := types.NewIDV7Random(), types.NewIDV7Random()
	for _, p := range []types.IDV7{plan, other} {
		exec(`INSERT INTO plans (id, name) VALUES ($1, $2)`, p, p.String())
	}
	workspace := func(p types.IDV7) types.IDV7 {
		t.Helper()
		ws := types.NewIDV7Random()
		exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Planned', $2)`, ws, ws.String())
		exec(`INSERT INTO workspaces_plans (workspace, plan) VALUES ($1, $2)`, ws, p)
		return ws
	}
	used, trashed, untouched := workspace(plan), workspace(plan), workspace(other)
	exec(`UPDATE workspaces SET deleted_at = NOW() WHERE id = $1`, trashed)

	// PostgreSQL refuses to delete a plan in use, with an error we tell.
	exec(`SAVEPOINT refused`)
	require.True(t, db.IsForeignKeyViolation(q.DeletePlan(t.Context(), plan)))
	exec(`ROLLBACK TO SAVEPOINT refused`)

	locked, err := q.LockPlan(t.Context(), plan)
	require.NoError(t, err)
	assert.Equal(t, plan, locked)
	taken, err := q.TakePlanOffWorkspaces(t.Context(), plan)
	require.NoError(t, err)
	ids := make([]types.IDV7, 0, len(taken))
	for _, w := range taken {
		ids = append(ids, w.ID)
		assert.Equal(t, w.ID.String(), w.Slug)
	}
	assert.ElementsMatch(t, []types.IDV7{used, trashed}, ids)
	require.NoError(t, q.DeletePlan(t.Context(), plan))

	row, err := q.SelectWorkspacePlan(t.Context(), used)
	require.NoError(t, err)
	assert.False(t, row.Plan.Valid)
	row, err = q.SelectWorkspacePlan(t.Context(), untouched)
	require.NoError(t, err)
	assert.Equal(t, other, row.Plan.IDV7)
	_, err = q.LockPlan(t.Context(), plan)
	require.True(t, db.IsErrNotFound(err))
}
