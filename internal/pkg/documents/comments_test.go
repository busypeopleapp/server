package documents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

var (
	threadColumns = []string{
		"id",
		"workspace",
		"document",
		"block",
		"quote",
		"created_by",
		"created_at",
		"resolved_at",
		"resolved_by",
		"task",
		"change_kind",
		"change_status",
		"change_status_name",
		"detached_at",
	}
	commentColumns = []string{"id", "thread", "body", "author", "created_at", "edited_at", "deleted_at"}
)

func Test_Instance_Threads(t *testing.T) {
	ws, doc := types.NewIDV7Random(), types.NewIDV7Random()
	kept, orphaned, fresh, page := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	opened := time.Now().Add(-time.Hour)
	saved := time.Now().Add(-time.Minute)

	i, m := getInstance(t)
	m.read.ExpectQuery("-- name: SelectThreads").WithArgs(doc).WillReturnRows(pgxmock.NewRows(threadColumns).
		AddRow(kept, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, db.FromString("ship it"), types.NullIDV7{}, opened, pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}).
		AddRow(orphaned, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, db.FromString("gone"), types.NullIDV7{}, opened, pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}).
		AddRow(fresh, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, db.FromString("new"), types.NullIDV7{}, time.Now(), pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}).
		AddRow(page, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, opened, pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}),
	)
	comment, body := types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectThreadComments").WithArgs([]types.IDV7{kept, orphaned, fresh, page}).
		WillReturnRows(pgxmock.NewRows(commentColumns).
			AddRow(comment, kept, body, types.NullIDV7{}, opened, pgtype.Timestamptz{}, pgtype.Timestamptz{}),
		)
	m.read.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
		WillReturnRows(pgxmock.NewRows([]string{"max_version"}).AddRow(int32(2)))
	verID := types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(doc, int32(2)).
		WillReturnRows(pgxmock.NewRows(versionRowColumns).AddRow(verID, doc, int32(2), []byte(`{}`), saved, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
	m.read.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(verID).
		WillReturnRows(pgxmock.NewRows(versionBlockJoinColumns).AddRow(types.NewIDV7Random(),
			repository.DocumentBlockTypeParagraph,
			[]byte(
				`{"type":"paragraph","content":[{"type":"text","text":"ship it","marks":[{"type":"comment","attrs":{"thread":"`+kept.String()+`"}}]}]}`,
			),
			pgtype.Text{}, types.NullIDV7{}, saved, saved, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)),
		)

	app, reactor := types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectCommentsBodies").WithArgs([]types.IDV7{body}).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "created_via_app", "created_via_app_name", "updated_via_app", "updated_via_app_name",
		}).AddRow(body, types.NewNullIDV7FromIDV7(&app), db.FromString("Claude"), types.NullIDV7{}, pgtype.Text{}))
	m.read.ExpectQuery("-- name: SelectCommentsReactions").WithArgs([]types.IDV7{comment}).
		WillReturnRows(pgxmock.NewRows([]string{"comment", "emoji", "users"}).
			AddRow(comment, "👍", []types.IDV7{reactor}))

	threads, err := i.Threads(t.Context(), doc)
	require.NoError(t, err)
	require.Len(t, threads, 4)
	require.NotNil(t, threads[0].Comments[0].ViaApp)
	assert.Equal(t, "Claude", threads[0].Comments[0].ViaApp.Name)
	assert.Nil(t, threads[0].Comments[0].EditedViaApp, "never edited")
	assert.Equal(t, []documents.Reaction{{Emoji: "👍", Users: []types.IDV7{reactor}}}, threads[0].Comments[0].Reactions)
	assert.False(t, threads[0].Orphaned, "still marked")
	assert.Len(t, threads[0].Comments, 1)
	assert.True(t, threads[1].Orphaned, "a later version dropped its mark")
	assert.False(t, threads[2].Orphaned, "opened after the latest version: not marked yet")
	assert.False(t, threads[3].Orphaned, "on the whole page: no mark to lose")
}

func Test_Instance_BlockThreads(t *testing.T) {
	ws, doc := types.NewIDV7Random(), types.NewIDV7Random()
	b1, b2, gone := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	onBlock, legacy, lost := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	opened := time.Now().Add(-time.Hour)
	saved := time.Now().Add(-time.Minute)
	expectLatest := func(m mocks, read bool) {
		mock := m.write
		if read {
			mock = m.read
		}
		verID := types.NewIDV7Random()
		mock.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"max_version"}).AddRow(int32(2)))
		mock.ExpectQuery("-- name: SelectDocumentVersionByNumber").WithArgs(doc, int32(2)).
			WillReturnRows(pgxmock.NewRows(versionRowColumns).AddRow(verID, doc, int32(2), []byte(`{}`), saved, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}))
		// The latest version holds b2, which replaced b1.
		mock.ExpectQuery("-- name: SelectDocumentVersionBlocks").WithArgs(verID).
			WillReturnRows(pgxmock.NewRows(versionBlockJoinColumns).AddRow(b2, repository.DocumentBlockTypeDiagram,
				[]byte(
					`{"type":"diagram"}`,
				), pgtype.Text{}, types.NullIDV7{}, saved, saved, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, int32(0)),
			)
	}

	t.Run("block threads follow their block, carry its older ids, and lose it", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectThreads").WithArgs(doc).WillReturnRows(pgxmock.NewRows(threadColumns).
			AddRow(onBlock, ws, types.NewNullIDV7FromIDV7(&doc), types.NewNullIDV7FromIDV7(&b2), pgtype.Text{}, types.NullIDV7{}, opened,
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}).
			AddRow(legacy, ws, types.NewNullIDV7FromIDV7(&doc), types.NewNullIDV7FromIDV7(&b1), pgtype.Text{}, types.NullIDV7{}, opened,
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}).
			AddRow(lost, ws, types.NewNullIDV7FromIDV7(&doc), types.NewNullIDV7FromIDV7(&gone), pgtype.Text{}, types.NullIDV7{}, opened,
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}),
		)
		m.read.ExpectQuery("-- name: SelectThreadComments").WithArgs([]types.IDV7{onBlock, legacy, lost}).
			WillReturnRows(pgxmock.NewRows(commentColumns))
		expectLatest(m, true)
		m.read.ExpectQuery("-- name: SelectBlockSuccessors").WithArgs([]types.IDV7{b1, gone}, []types.IDV7{b2}).
			WillReturnRows(pgxmock.NewRows([]string{"current", "stale"}).AddRow(b2, b1))
		m.read.ExpectQuery("-- name: SelectBlockAncestors").WithArgs([]types.IDV7{b2, gone}).
			WillReturnRows(pgxmock.NewRows([]string{"current", "previous"}).AddRow(b2, b1))

		threads, err := i.Threads(t.Context(), doc)
		require.NoError(t, err)
		require.Len(t, threads, 3)
		for _, th := range threads[:2] {
			assert.Equal(t, documents.AnchorBlock, th.Anchor)
			assert.Equal(t, b2, th.Block.IDV7, "the current id")
			assert.Equal(t, []types.IDV7{b2, b1}, th.BlockIDs)
			assert.False(t, th.Orphaned)
		}
		assert.True(t, threads[2].Orphaned, "its block is gone")
	})

	t.Run(
		"a block thread opens on the block that replaced the one sent; an unknown one is refused",
		func(t *testing.T) {
			i, m := getInstance(t)
			actor := types.NewIDV7Random()
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
				WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws, Name: "Spec"}.values()...))
			expectLatest(m, false)
			m.write.ExpectQuery("-- name: SelectBlockSuccessors").WithArgs([]types.IDV7{b1}, []types.IDV7{b2}).
				WillReturnRows(pgxmock.NewRows([]string{"current", "stale"}).AddRow(b2, b1))
			// The thread is stored on b2 (the insert then fails, to stop here).
			m.write.ExpectQuery("-- name: InsertThread").
				WithArgs(ws, doc, types.NewNullIDV7FromIDV7(&b2), pgtype.Text{}, types.NewNullIDV7FromIDV7(&actor)).
				WillReturnError(errors.New("stop"))
			m.write.ExpectRollback()
			_, err := i.CreateThread(t.Context(), documents.CreateThreadParams{
				Workspace: ws, Document: doc, Block: types.NewNullIDV7FromIDV7(&b1), Actor: &actor,
			})
			require.ErrorIs(t, err, db.ErrDB)

			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
				WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws, Name: "Spec"}.values()...))
			expectLatest(m, false)
			m.write.ExpectQuery("-- name: SelectBlockSuccessors").WithArgs([]types.IDV7{gone}, []types.IDV7{b2}).
				WillReturnRows(pgxmock.NewRows([]string{"current", "stale"}))
			m.write.ExpectRollback()
			_, err = i.CreateThread(t.Context(), documents.CreateThreadParams{
				Workspace: ws, Document: doc, Block: types.NewNullIDV7FromIDV7(&gone), Actor: &actor,
			})
			require.ErrorIs(t, err, documents.ErrNoSuchBlock)
		},
	)
}

func Test_Instance_ResolveThread(t *testing.T) {
	ws, doc, thread, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a thread of another page is unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectThread").WithArgs(thread).WillReturnRows(pgxmock.NewRows(threadColumns).
			AddRow(thread, ws, types.NewNullIDV7FromIDV7(new(types.NewIDV7Random())), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, time.Now(),
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}),
		)
		m.write.ExpectRollback()

		_, err := i.ResolveThread(t.Context(), ws, doc, thread, true, &actor)
		require.ErrorIs(t, err, documents.ErrNoSuchThread)
	})

	t.Run("resolving records who and when", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectThread").WithArgs(thread).WillReturnRows(pgxmock.NewRows(threadColumns).
			AddRow(thread, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, time.Now(),
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}),
		)
		m.write.ExpectQuery("-- name: SetThreadResolved").WithArgs(thread, true, types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(pgxmock.NewRows(threadColumns).AddRow(thread, ws, types.NewNullIDV7FromIDV7(&doc), types.NullIDV7{}, pgtype.Text{},
				types.NullIDV7{}, time.Now(), db.FromTime(time.Now()), types.NewNullIDV7FromIDV7(&actor),
				types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}))
		expectLive(m, documents.EventCommentsChanged)
		m.write.ExpectCommit()

		th, err := i.ResolveThread(t.Context(), ws, doc, thread, true, &actor)
		require.NoError(t, err)
		assert.NotNil(t, th.ResolvedAt)
	})
}
