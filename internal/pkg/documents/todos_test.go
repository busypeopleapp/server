package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// todo is a to-do list holding one item linked to a task.
func todo(task types.IDV7, checked bool) string {
	state := "false"
	if checked {
		state = "true"
	}
	return `{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":` + state + `,"task":"` +
		task.String() + `"},"content":[{"type":"paragraph","content":[{"type":"text","text":"ship"}]}]}]}`
}

// expectTask stages a task of a project of a workspace.
func expectTask(t *testing.T, m mocks, task, ws types.IDV7, completed bool, tx bool) {
	t.Helper()
	project := types.NewIDV7Random()
	got := projectsPkg.Task{ID: task, Project: project}
	if completed {
		got.CompletedAt = new(time.Now())
	}
	p := projectsMocks.NewProject(t)
	p.On("Workspace").Return(ws).Maybe()
	if tx {
		m.projects.On("GetTask", mock.Anything, task, mock.Anything).Return(got, nil).Once()
		m.projects.On("Get", mock.Anything, project, mock.Anything).Return(p, nil).Once()
		return
	}
	m.projects.On("GetTask", mock.Anything, task).Return(got, nil).Once()
	m.projects.On("Get", mock.Anything, project).Return(p, nil).Once()
}

func Test_Instance_LinkedTodos(t *testing.T) {
	docID, wsID, task := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a save takes the task's state and links the page to it", func(t *testing.T) {
		i, m := getInstance(t)
		expectFileBlockPrelude(t, m, docID, wsID)
		expectTask(t, m, task, wsID, true, true)
		m.write.ExpectExec("-- name: DeleteStaleTodoTaskLinks").WithArgs(docID, []types.IDV7{task}).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertTodoTaskLinks").WithArgs(docID, types.NullIDV7{}, []types.IDV7{task}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: DeleteDocumentReferences").WithArgs(docID).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertDocumentReferences").
			WithArgs(wsID, docID, repository.DocumentsReferenceKindTask, []types.IDV7{task}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		stored := &captureArg{}
		rowID := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeTaskList, stored, pgxmock.AnyArg(), pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).AddRow(rowID, repository.DocumentBlockTypeTaskList,
				[]byte(
					`{}`,
				), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
			)
		expectVersion(m, docID, 1, &captureArg{}, rowID)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   blocksOf(t, `{"type":"doc","content":[`+todo(task, false)+`]}`),
		})
		require.NoError(t, err)
		assert.Contains(t, string(stored.value), `"checked":true`)
	})

	t.Run("a save unlinks a to-do whose task was deleted, and keeps it", func(t *testing.T) {
		i, m := getInstance(t)
		gone := types.NewIDV7Random()
		expectFileBlockPrelude(t, m, docID, wsID)
		m.projects.On("GetTask", mock.Anything, gone, mock.Anything).
			Return(projectsPkg.Task{}, projectsPkg.ErrNoSuchTask).Once()
		m.write.ExpectExec("-- name: DeleteStaleTodoTaskLinks").WithArgs(docID, []types.IDV7(nil)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: DeleteDocumentReferences").WithArgs(docID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		stored := &captureArg{}
		rowID := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertDocumentBlock").
			WithArgs(repository.DocumentBlockTypeTaskList, stored, pgxmock.AnyArg(), pgxmock.AnyArg(),
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(blockRowColumns).AddRow(rowID, repository.DocumentBlockTypeTaskList,
				[]byte(`{}`), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{},
				types.NullIDV7{}, pgtype.Text{}),
			)
		expectVersion(m, docID, 1, &captureArg{}, rowID)

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   blocksOf(t, `{"type":"doc","content":[`+todo(gone, true)+`]}`),
		})
		require.NoError(t, err)
		assert.NotContains(t, string(stored.value), gone.String(), "the link is dropped")
		assert.Contains(t, string(stored.value), `"text":"ship"`, "the to-do stays")
		assert.Contains(t, string(stored.value), `"checked":true`, "with the state it had")
	})

	t.Run("a task of another workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectFileBlockPrelude(t, m, docID, wsID)
		expectTask(t, m, task, types.NewIDV7Random(), false, true)
		m.write.ExpectRollback()

		_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
			Document: docID,
			Blocks:   blocksOf(t, `{"type":"doc","content":[`+todo(task, false)+`]}`),
		})
		require.ErrorIs(t, err, documents.ErrInvalidBlock)
	})

	t.Run("a reader sees the task's live state", func(t *testing.T) {
		i, m := getInstance(t)
		gone := types.NewIDV7Random()
		expectTask(t, m, task, wsID, false, false)
		m.projects.On("GetTask", mock.Anything, gone).Return(projectsPkg.Task{}, projectsPkg.ErrNoSuchTask).Once()

		blocks, err := i.WithTaskStates(t.Context(), wsID, []documents.Block{
			{Content: []byte(todo(task, true))},
			{Content: []byte(todo(gone, true))},
			{Content: []byte(`{"type":"paragraph"}`)},
		})
		require.NoError(t, err)
		assert.Contains(t, string(blocks[0].Content), `"checked":false`)
		assert.JSONEq(t, todo(gone, true), string(blocks[1].Content), "a gone task leaves the to-do as stored")
		assert.JSONEq(t, `{"type":"paragraph"}`, string(blocks[2].Content))
	})
}
