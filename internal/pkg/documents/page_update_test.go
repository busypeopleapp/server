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
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_PageVersion(t *testing.T) {
	doc := types.NewIDV7Random()

	t.Run("an older version is a conflict", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"max_version"}).AddRow(int32(3)))

		_, _, err := i.PageVersion(t.Context(), doc, 2)
		require.ErrorIs(t, err, documents.ErrVersionConflict)
	})

	t.Run("0 reads the latest", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"max_version"}).AddRow(int32(3)))
		verID, block := types.NewIDV7Random(), types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(doc, int32(3)).
			WillReturnRows(pgxmock.NewRows(versionRowColumns).
				AddRow(verID, doc, int32(3), []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		m.read.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(verID).
			WillReturnRows(pgxmock.NewRows(versionBlockJoinColumns).AddRow(block,
				repository.DocumentBlockTypeParagraph, []byte(`{"type":"paragraph"}`), pgtype.Text{}, types.NullIDV7{},
				time.Now(), time.Now(), types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)))

		version, blocks, err := i.PageVersion(t.Context(), doc, 0)
		require.NoError(t, err)
		assert.Equal(t, int32(3), version)
		require.Len(t, blocks, 1)
		assert.Equal(t, block, blocks[0].ID)
	})
}

func Test_Instance_UpdatePage(t *testing.T) {
	ws, doc, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	lock := func(m mocks, row docRow, latest int32) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(doc).WillReturnRows(row.rows())
		if latest > 0 {
			expectLatest(m, doc, latest)
		}
	}
	blocks := &[]documents.NewBlock{}

	t.Run("a page of another workspace is unknown", func(t *testing.T) {
		i, m := getInstance(t)
		lock(m, docRow{ID: doc, Workspace: types.NewIDV7Random()}, 0)
		m.write.ExpectRollback()

		_, _, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 2, Blocks: blocks, Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrNoSuchDocument)
	})

	t.Run("a page changed since the version is a conflict", func(t *testing.T) {
		i, m := getInstance(t)
		lock(m, docRow{ID: doc, Workspace: ws}, 3)
		m.write.ExpectRollback()

		_, _, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 2, Blocks: blocks, Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrVersionConflict)
	})

	t.Run("steps waiting for a snapshot refuse new content", func(t *testing.T) {
		i, m := getInstance(t)
		lock(m, docRow{ID: doc, Workspace: ws}, 2)
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 7, 0, db.FromInt4(2), 5))
		m.write.ExpectRollback()

		_, _, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 2, Blocks: blocks, Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrLiveEditing)
	})

	// Steps pushed before the abandon delay, waiting for a snapshot.
	abandoned := func(m mocks) {
		lock(m, docRow{ID: doc, Workspace: ws}, 2)
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(
			collabRowAt(doc, 7, 0, db.FromInt4(2), 5, time.Now().Add(-documents.AbandonedStepsAfter-time.Second)),
		)
	}
	room := "document:" + doc.String()

	t.Run("old steps with an editor on the page refuse new content", func(t *testing.T) {
		i, m := getInstance(t)
		abandoned(m)
		m.realtime.On("RoomMembers", mock.Anything, room).Return([]types.IDV7{actor}, nil).Once()
		m.write.ExpectRollback()

		_, _, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 2, Blocks: blocks, Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrLiveEditing)
	})

	t.Run("old steps refuse new content when the editors cannot be read", func(t *testing.T) {
		i, m := getInstance(t)
		abandoned(m)
		m.realtime.On("RoomMembers", mock.Anything, room).Return([]types.IDV7(nil), assert.AnError).Once()
		m.write.ExpectRollback()

		_, _, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 2, Blocks: blocks, Actor: &actor,
		})
		require.ErrorIs(t, err, documents.ErrLiveEditing)
	})

	t.Run("abandoned steps are dropped by the new content", func(t *testing.T) {
		i, m := getInstance(t)
		abandoned(m)
		m.realtime.On("RoomMembers", mock.Anything, room).Return([]types.IDV7(nil), nil).Once()
		expectLatestBlocks(m, doc, 2)
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws}.rows())
		expectLatestBlocks(m, doc, 2)
		expectReferences(m, doc)
		expectVersionRows(m, doc, 3, &captureArg{})
		expectNotLive(m)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.AnythingOfType("*messages.DocumentVersionCreated"), mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		expectLive(m, documents.EventVersionCreated)
		m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"project"}))
		expectLatestBlocks(m, doc, 3)
		m.write.ExpectQuery("-- name: SelectThreads").WithArgs(doc).WillReturnRows(pgxmock.NewRows(threadColumns))
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws, Name: "Spec"}.rows())
		m.write.ExpectCommit()

		_, version, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 2, Blocks: blocks, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(3), version)
	})

	t.Run("threads on replaced text become threads on the page", func(t *testing.T) {
		i, m := getInstance(t)
		heading, marked, thread, kept := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		headingJSON := `{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plans"}]}`
		markedJSON := `{"type":"paragraph","content":[{"type":"text","text":"Old","marks":[{"type":"comment",` +
			`"attrs":{"thread":"` + thread.String() + `"}}]}]}`
		previous := []prevBlock{
			{id: heading, blockType: repository.DocumentBlockTypeHeading, content: headingJSON},
			{id: marked, blockType: repository.DocumentBlockTypeParagraph, content: markedJSON},
		}
		lock(m, docRow{ID: doc, Workspace: ws}, 1)
		m.write.ExpectQuery("-- name: LockCollab").WithArgs(doc).WillReturnRows(collabRow(doc, 0, 0, pgtype.Int4{}, 0))
		expectLatestBlocks(m, doc, 1, previous...)
		// The new version keeps the heading only.
		m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws}.rows())
		expectLatestBlocks(m, doc, 1, previous...)
		expectReferences(m, doc)
		expectVersionRows(m, doc, 2, &captureArg{}, heading)
		// Announced, its commit is the update's.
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
				pgtype.Text{}, pgtype.Timestamptz{}).
			AddRow(kept, ws, types.NewNullIDV7FromIDV7(&doc), types.NewNullIDV7FromIDV7(&heading), pgtype.Text{},
				types.NullIDV7{}, time.Now(), pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{},
				types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}),
		)
		m.write.ExpectExec("-- name: DetachThreads").WithArgs(doc, []types.IDV7{thread}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectLive(m, documents.EventCommentsChanged)
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(docRow{ID: doc, Workspace: ws, Name: "Spec"}.rows())
		m.write.ExpectCommit()

		d, version, err := i.UpdatePage(t.Context(), documents.UpdatePageParams{
			Workspace: ws, Document: doc, Version: 1, Actor: &actor,
			Blocks: &[]documents.NewBlock{{
				ID: types.NewNullIDV7FromIDV7(&heading), BlockType: documents.BlockTypeHeading,
				Content: []byte(headingJSON),
			}},
		})
		require.NoError(t, err)
		assert.Equal(t, int32(2), version)
		assert.Equal(t, doc, d.ID)
	})
}

// expectLatestBlocks stages a page's latest version and its blocks.
func expectLatestBlocks(m mocks, doc types.IDV7, latest int32, blocks ...prevBlock) {
	expectLatest(m, doc, latest)
	verID := types.NewIDV7Random()
	m.write.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(doc, latest).
		WillReturnRows(m.write.NewRows(versionRowColumns).
			AddRow(verID, doc, latest, []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
	rows := m.write.NewRows(versionBlockJoinColumns)
	for idx, b := range blocks {
		rows.AddRow(b.id, b.blockType, []byte(b.content), pgtype.Text{}, types.NullIDV7{}, time.Now(), time.Now(),
			b.file, types.NullIDV7{}, pgtype.Text{}, int32(idx))
	}
	m.write.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(verID).WillReturnRows(rows)
}
