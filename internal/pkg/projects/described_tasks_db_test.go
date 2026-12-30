package projects_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_DescribedTasks(t *testing.T) {
	document, task := types.NewIDV7Random(), types.NewIDV7Random()
	asked := []types.IDV7{document, types.NewIDV7Random()}

	t.Run("by document", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectTasksByDescriptionDocuments").WithArgs(asked).
			WillReturnRows(pgxmock.NewRows([]string{"document", "task"}).AddRow(document, task))
		got, err := i.DescribedTasks(t.Context(), asked)
		require.NoError(t, err)
		assert.Equal(t, map[types.IDV7]types.IDV7{document: task}, got)
	})

	t.Run("a failure", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectTasksByDescriptionDocuments").WithArgs(asked).WillReturnError(assert.AnError)
		_, err := i.DescribedTasks(t.Context(), asked)
		require.Error(t, err)
	})
}

func Test_Instance_DescribedTasks_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	web := s.project("Web", 0, false, s.user())
	task := s.task(seedTask{name: "Fix login", project: web})
	other := s.task(seedTask{name: "Other", project: web})
	s.task(seedTask{name: "Not described", project: web})
	s.describe(task, "", "Today")
	s.describe(other, "", "Tomorrow")
	var description types.IDV7
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT description_document FROM tasks WHERE id = $1`, task).
		Scan(&description))
	page := types.NewIDV7Random()
	s.exec(`INSERT INTO documents (id, name, workspace, profile) VALUES ($1, 'Plan', $2, 'page')`, page, s.ws)

	i, _ := getInstance(t)
	got, err := i.DescribedTasks(t.Context(), []types.IDV7{page, description, types.NewIDV7Random()}, tx)
	require.NoError(t, err)
	assert.Equal(t, map[types.IDV7]types.IDV7{description: task}, got)
}
