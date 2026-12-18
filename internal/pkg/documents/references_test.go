package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

func Test_CollectReferences(t *testing.T) {
	member, page, task, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	message, event, todo := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	blocks := blocksOf(t, `{"type":"doc","content":[
		{"type":"paragraph","content":[{"type":"mention","attrs":{"kind":"member","id":"`+member.String()+`"}},
			{"type":"mention","attrs":{"kind":"page","id":"`+page.String()+`"}}]},
		{"type":"pageLink","attrs":{"document":"`+page.String()+`"}},
		{"type":"columns","content":[{"type":"column","content":[{"type":"messageQuote",
			"attrs":{"chat":"`+types.NewIDV7Random().String()+`","message":"`+message.String()+`"}}]},
			{"type":"column","content":[{"type":"eventCard","attrs":{"event":"`+event.String()+`"}}]}]},
		{"type":"widget","attrs":{"kind":"project.taskList","target":"`+project.String()+`","config":{}}},
		{"type":"widget","attrs":{"kind":"task.card","target":"`+task.String()+`","config":{}}},
		{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false,"task":"`+todo.String()+`"},
			"content":[{"type":"paragraph"}]}]}]}`)

	refs := documents.CollectReferences(blocks)
	assert.Equal(t, []types.IDV7{member}, refs[documents.ReferenceMember])
	assert.Equal(t, []types.IDV7{page}, refs[documents.ReferencePage], "a page referenced twice counts once")
	assert.Equal(t, []types.IDV7{message}, refs[documents.ReferenceMessage])
	assert.Equal(t, []types.IDV7{event}, refs[documents.ReferenceEvent])
	assert.Equal(t, []types.IDV7{project}, refs[documents.ReferenceProject])
	assert.Equal(t, []types.IDV7{task, todo}, refs[documents.ReferenceTask])
	assert.Empty(t, refs[documents.ReferenceGroup])
}

func Test_Instance_CreateVersion_References(t *testing.T) {
	docID, wsID, page := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	expectFileBlockPrelude(t, m, docID, wsID)
	m.write.ExpectExec("-- name: DeleteStaleTodoTaskLinks").WithArgs(docID, []types.IDV7(nil)).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	m.write.ExpectExec("-- name: DeleteDocumentReferences").WithArgs(docID).
		WillReturnResult(pgxmock.NewResult("DELETE", 2))
	m.write.ExpectExec("-- name: InsertDocumentReferences").
		WithArgs(wsID, docID, repository.DocumentsReferenceKindPage, []types.IDV7{page}).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	rowID := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: InsertDocumentBlock").
		WithArgs(repository.DocumentBlockTypePageLink, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(blockRowColumns).AddRow(rowID, repository.DocumentBlockTypePageLink,
			[]byte(
				`{}`,
			), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}),
		)
	expectVersion(m, docID, 1, &captureArg{}, rowID)

	_, err := i.CreateVersion(t.Context(), documents.CreateVersionParams{
		Document: docID,
		Blocks: blocksOf(
			t,
			`{"type":"doc","content":[{"type":"pageLink","attrs":{"document":"`+page.String()+`"}}]}`,
		),
	})
	require.NoError(t, err)
}

func Test_Instance_NotifyReference(t *testing.T) {
	task, ws, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	change := documents.ReferenceChange{Kind: documents.ReferenceTask, ID: task, Action: documents.ReferenceDeleted}
	expectWorkspaces := func(m mocks, workspaces ...types.IDV7) {
		rows := pgxmock.NewRows([]string{"workspace"})
		for _, w := range workspaces {
			rows.AddRow(w)
		}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectReferencingWorkspaces").
			WithArgs(repository.DocumentsReferenceKindTask, task).WillReturnRows(rows)
	}

	t.Run("each referencing workspace is told", func(t *testing.T) {
		i, m := getInstance(t)
		expectWorkspaces(m, ws, other)
		for range 2 {
			expectLiveData(m, documents.EventReferenceChanged, func(e documents.LiveEvent) bool {
				return e.Reference != nil && *e.Reference == change
			})
		}
		m.write.ExpectCommit()

		require.NoError(t, i.NotifyReference(t.Context(), change, nil))
	})

	t.Run("only the given workspace", func(t *testing.T) {
		i, m := getInstance(t)
		expectWorkspaces(m, ws, other)
		m.broker.On("Publish", mock.Anything, broker.ChannelDocuments,
			mock.MatchedBy(func(msg *messages.DocumentEvent) bool { return msg.WorkspaceID == other }),
			mock.Anything, mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		require.NoError(t, i.NotifyReference(t.Context(), change, &other))
	})

	t.Run("nothing when no document references it", func(t *testing.T) {
		i, m := getInstance(t)
		expectWorkspaces(m)
		m.write.ExpectCommit()

		require.NoError(t, i.NotifyReference(t.Context(), change, nil))
	})
}
