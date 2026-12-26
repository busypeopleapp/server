package documents_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_MarkdownBlocks(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("Markdown becomes blocks", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Domain", mock.Anything).Return("busypeople.test", nil).Once()

		blocks, err := i.MarkdownBlocks(t.Context(), ws, "## Plans\n\nShip **it**.")
		require.NoError(t, err)
		require.Len(t, blocks, 2)
		assert.Equal(t, documents.BlockTypeHeading, blocks[0].BlockType)
		assert.Equal(t, "## Plans\n\nShip **it**.", documents.ContentMarkdown([]documents.Block{
			{Content: blocks[0].Content}, {Content: blocks[1].Content},
		}, documents.LinkBase{}))
	})

	t.Run("Markdown showing nothing has no block", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Domain", mock.Anything).Return("busypeople.test", nil).Once()

		blocks, err := i.MarkdownBlocks(t.Context(), ws, " \n ")
		require.NoError(t, err)
		assert.Empty(t, blocks)
	})

	t.Run("too much Markdown is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("Domain", mock.Anything).Return("busypeople.test", nil).Once()

		_, err := i.MarkdownBlocks(t.Context(), ws, strings.Repeat("a", documents.MaxImportSize+1))
		require.ErrorIs(t, err, documents.ErrInvalidImport)
	})
}

func Test_Instance_SaveMarkdown(t *testing.T) {
	ws, doc, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a version changed since is a conflict", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"max_version"}).AddRow(int32(3)))

		_, err := i.SaveMarkdown(t.Context(), documents.SaveMarkdownParams{
			Workspace: ws, Document: doc, Version: 2, Markdown: "Text", Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrVersionConflict)
	})

	t.Run("a comment's body is not written in Markdown", func(t *testing.T) {
		i, m := getInstance(t)
		expectReadLatestBlocks(m, doc, 1)
		m.workspaces.On("Domain", mock.Anything).Return("busypeople.test", nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws, Profile: repository.DocumentProfileComment}.rows())
		m.write.ExpectRollback()

		_, err := i.SaveMarkdown(t.Context(), documents.SaveMarkdownParams{
			Workspace: ws, Document: doc, Markdown: "Text", Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrNoSuchDocument)
	})

	t.Run("the blocks written as they were are kept, the threads of the others detached", func(t *testing.T) {
		i, m := getInstance(t)
		heading, marked, thread := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		headingJSON := `{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plans"}]}`
		markedJSON := `{"type":"paragraph","content":[{"type":"text","text":"Old","marks":[{"type":"comment",` +
			`"attrs":{"thread":"` + thread.String() + `"}}]}]}`
		previous := []prevBlock{
			{id: heading, blockType: repository.DocumentBlockTypeHeading, content: headingJSON},
			{id: marked, blockType: repository.DocumentBlockTypeParagraph, content: markedJSON},
		}
		expectReadLatestBlocks(m, doc, 1, previous...)
		m.workspaces.On("Domain", mock.Anything).Return("busypeople.test", nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws}.rows())
		expectLatest(m, doc, 1)
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 0, 0, pgtype.Int4{}, 0))
		expectLatestBlocks(m, doc, 1, previous...)
		// The new version keeps the heading only, under its id.
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws}.rows())
		expectLatestBlocks(m, doc, 1, previous...)
		expectReferences(m, doc)
		expectVersionRows(m, doc, 2, &captureArg{}, heading)
		expectNotLive(m)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"), mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"project"}))
		expectLatestBlocks(m, doc, 2, previous[0])
		m.write.ExpectQuery("-- name: SelectThreads").WithArgs(doc).WillReturnRows(pgxmock.NewRows(threadColumns).
			AddRow(thread, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, db.FromString("Old"), types.NullIDV7{},
				time.Now(), pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{},
				pgtype.Text{}, pgtype.Timestamptz{}),
		)
		m.write.ExpectExec("-- name: DetachThreads").WithArgs(doc, []types.IDV7{thread}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectLive(m, documents.EventCommentsChanged)
		m.write.ExpectCommit()

		v, err := i.SaveMarkdown(t.Context(), documents.SaveMarkdownParams{
			Workspace: ws, Document: doc, Version: 1, Markdown: "## Plans\n", Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(2), v.Version)
	})
}

// expectReadLatestBlocks stages a document's latest version and its
// blocks, read outside a transaction.
func expectReadLatestBlocks(m mocks, doc types.IDV7, latest int32, blocks ...prevBlock) {
	m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
		WillReturnRows(m.read.NewRows([]string{"max_version"}).AddRow(latest))
	verID := types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(doc, latest).
		WillReturnRows(m.read.NewRows(versionRowColumns).
			AddRow(verID, doc, latest, []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
	rows := m.read.NewRows(versionBlockJoinColumns)
	for idx, b := range blocks {
		rows.AddRow(b.id, b.blockType, []byte(b.content), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(),
			b.file, types.NullIDV7{}, pgtype.Text{}, int32(idx))
	}
	m.read.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(verID).WillReturnRows(rows)
}
