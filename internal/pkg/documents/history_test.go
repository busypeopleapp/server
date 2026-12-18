package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Approve(t *testing.T) {
	ws, doc, user, owner := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("only the latest version can be approved", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws}.values()...))
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(3)))
		m.write.ExpectRollback()

		_, err := i.Approve(t.Context(), documents.ApproveParams{
			Workspace: ws, Document: doc, Version: 2, User: user, Decision: repository.DocumentApprovalDecisionApproved,
		})
		require.ErrorIs(t, err, documents.ErrNotLatestVersion)
	})

	t.Run("a decision is recorded and told to the owners", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws}.values()...))
		m.write.ExpectQuery("-- name: SelectMaxDocumentVersion").WithArgs(doc).
			WillReturnRows(m.write.NewRows([]string{"max_version"}).AddRow(int32(3)))
		m.write.ExpectQuery("-- name: UpsertApproval").
			WithArgs(doc, int32(3), user, repository.DocumentApprovalDecisionChangesRequested, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows([]string{"document", "version", "user", "decision", "note", "created_at"}).
				AddRow(doc, int32(3), user, repository.DocumentApprovalDecisionChangesRequested, pgtype.Text{}, time.Now()),
			)
		m.write.ExpectQuery("-- name: SelectDocumentOwners").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(owner).AddRow(user))
		m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return assert.Equal(t, []types.IDV7{owner}, p.Users) && p.Kind == documents.NotificationApproval &&
				p.Refresh
		})).Return(nil, nil).Once()
		expectLive(m, documents.EventApprovalsChanged)
		m.write.ExpectCommit()

		a, err := i.Approve(t.Context(), documents.ApproveParams{
			Workspace: ws, Document: doc, Version: 3, User: user,
			Decision: repository.DocumentApprovalDecisionChangesRequested,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(3), a.Version)
	})

	t.Run("an unknown decision is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Approve(t.Context(), documents.ApproveParams{Document: doc, Decision: "maybe"})
		require.ErrorIs(t, err, documents.ErrInvalidDecision)
	})
}

func Test_Instance_BlockHistory(t *testing.T) {
	doc, block, previous := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	app := types.NewIDV7Random()
	columns := []string{
		"id",
		"block_type",
		"content",
		"text_content",
		"created_by",
		"created_at",
		"via_app",
		"via_app_name",
	}

	t.Run("a block and the states it replaced", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectBlockHistory").WithArgs(block, doc).
			WillReturnRows(pgxmock.NewRows(columns).
				AddRow(block, repository.DocumentBlockTypeParagraph, []byte(`{"type":"paragraph"}`), pgtype.Text{String: "b", Valid: true}, types.NullIDV7{}, time.Now(),
					types.NewNullIDV7FromIDV7(&app), db.FromString("Claude")).
				AddRow(previous, repository.DocumentBlockTypeParagraph, []byte(`{"type":"paragraph"}`), pgtype.Text{String: "a", Valid: true}, types.NullIDV7{}, time.Now(),
					types.NullIDV7{}, pgtype.Text{}),
			)
		history, err := i.BlockHistory(t.Context(), doc, block)
		require.NoError(t, err)
		require.Len(t, history, 2)
		assert.Equal(t, "a", *history[1].Markdown)
		assert.Equal(t, &viaapp.Mark{App: &app, Name: "Claude"}, history[0].ViaApp)
		assert.Nil(t, history[1].ViaApp)
	})

	t.Run("a block of another document is unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectBlockHistory").WithArgs(block, doc).WillReturnRows(pgxmock.NewRows(columns))
		_, err := i.BlockHistory(t.Context(), doc, block)
		require.ErrorIs(t, err, documents.ErrNoSuchBlock)
	})
}
