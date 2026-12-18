package documents_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_StartHere(t *testing.T) {
	ws, admin, doc := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	expectDoc := func(m mocks, r docRow) {
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(r.values()...))
	}

	t.Run("a page is pinned last", func(t *testing.T) {
		i, m := getInstance(t)
		expectDoc(m, docRow{ID: doc, Workspace: ws})
		m.write.ExpectQuery("-- name: PinStartHere").
			WithArgs(ws, doc, types.NewNullIDV7FromIDV7(&admin), int32(documents.MaxStartHere)).
			WillReturnRows(pgxmock.NewRows([]string{"pinned"}).AddRow(pgtype.Bool{Bool: true, Valid: true}))
		require.NoError(t, i.PinStartHere(t.Context(), ws, doc, admin))
	})

	t.Run("past the limit, it is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectDoc(m, docRow{ID: doc, Workspace: ws})
		m.write.ExpectQuery("-- name: PinStartHere").WithArgs(ws, doc, pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"pinned"}).AddRow(pgtype.Bool{Bool: false, Valid: true}))
		require.ErrorIs(t, i.PinStartHere(t.Context(), ws, doc, admin), documents.ErrTooManyStartHere)
	})

	t.Run("only a page of the workspace, not trashed", func(t *testing.T) {
		for want, r := range map[error]docRow{
			documents.ErrNotPage:        {ID: doc, Workspace: ws, Profile: repository.DocumentProfileTaskDescription},
			documents.ErrNoSuchDocument: {ID: doc, Workspace: types.NewIDV7Random()},
		} {
			i, m := getInstance(t)
			expectDoc(m, r)
			require.ErrorIs(t, i.PinStartHere(t.Context(), ws, doc, admin), want)
		}
		i, m := getInstance(t)
		expectDoc(m, docRow{ID: doc, Workspace: ws, Trashed: true})
		require.ErrorIs(t, i.PinStartHere(t.Context(), ws, doc, admin), documents.ErrNoSuchDocument)
	})

	t.Run("an order puts the pages given first, the others after in their order", func(t *testing.T) {
		other, third := types.NewIDV7Random(), types.NewIDV7Random()
		pinned := func(m mocks) {
			m.write.ExpectQuery("-- name: SelectStartHereIDs").WithArgs(ws).
				WillReturnRows(pgxmock.NewRows([]string{"document"}).AddRow(doc).AddRow(other).AddRow(third))
		}
		for _, order := range [][]types.IDV7{{doc, doc}, {doc, types.NewIDV7Random()}} {
			i, m := getInstance(t)
			pinned(m)
			require.ErrorIs(t, i.OrderStartHere(t.Context(), ws, order), documents.ErrInvalidStartHereOrder)
		}
		i, m := getInstance(t)
		pinned(m)
		m.write.ExpectExec("-- name: SetStartHereOrder").WithArgs(ws, []types.IDV7{third, doc, other}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 3))
		require.NoError(t, i.OrderStartHere(t.Context(), ws, []types.IDV7{third}))
	})
}
