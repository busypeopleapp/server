package documents_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_TeamStartHere(t *testing.T) {
	ws, admin, doc, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a page is pinned last in a group's list", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws}.values()...))
		m.write.ExpectQuery("-- name: PinTeamStartHere").
			WithArgs(group, doc, ws, types.NewNullIDV7FromIDV7(&group), types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&admin), int32(documents.MaxStartHere)).
			WillReturnRows(pgxmock.NewRows([]string{"pinned"}).AddRow(pgtype.Bool{Bool: true, Valid: true}))
		require.NoError(t, i.PinTeamStartHere(t.Context(), ws, documents.GroupStartHere(group), doc, admin))
	})

	t.Run("a page of another workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).
				AddRow(docRow{ID: doc, Workspace: types.NewIDV7Random()}.values()...))
		require.ErrorIs(t, i.PinTeamStartHere(t.Context(), ws, documents.ProjectStartHere(group), doc, admin),
			documents.ErrNoSuchDocument)
	})

	t.Run("an order puts the pages given first", func(t *testing.T) {
		other := types.NewIDV7Random()
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: SelectTeamStartHereIDs").WithArgs(group).
			WillReturnRows(pgxmock.NewRows([]string{"document"}).AddRow(doc).AddRow(other))
		m.write.ExpectExec("-- name: SetTeamStartHereOrder").WithArgs(group, []types.IDV7{other, doc}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		require.NoError(t, i.OrderTeamStartHere(t.Context(), documents.ProjectStartHere(group), []types.IDV7{other}))
	})
}

func Test_Instance_HomeStartHere(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	viewer := documents.Viewer{User: admin, Admin: true}
	columns := append([]string{"kind", "team", "team_name", "team_slug"}, documentRowColumns...)
	row := func(rows *pgxmock.Rows, kind string, team types.NullIDV7, name, slug string, doc types.IDV7) {
		rows.AddRow(append([]any{kind, team, name, slug}, docRow{ID: doc, Workspace: ws, Name: "Page"}.values()...)...)
	}

	t.Run("a page in several lists comes once, at its first place, with every list", func(t *testing.T) {
		welcome, tools := types.NewIDV7Random(), types.NewIDV7Random()
		group, project := types.NewIDV7Random(), types.NewIDV7Random()
		i, m := getInstance(t)
		rows := m.read.NewRows(columns)
		row(rows, "workspace", types.NullIDV7{}, "", "", welcome)
		row(rows, "group", types.NewNullIDV7FromIDV7(&group), "Design", "", welcome)
		row(rows, "project", types.NewNullIDV7FromIDV7(&project), "Apollo", "apollo", tools)
		m.read.ExpectQuery("-- name: SelectHomeStartHere").WithArgs(anyArgs(8)...).WillReturnRows(rows)
		m.labels.EXPECT().DocumentsLabels(mock.Anything, []types.IDV7{welcome, tools}).
			Return(map[types.IDV7][]labels.Label{}, nil)

		pages, err := i.HomeStartHere(t.Context(), ws, viewer)
		require.NoError(t, err)
		require.Len(t, pages, 2)
		assert.Equal(t, welcome, pages[0].ID)
		assert.Equal(t, []documents.StartHereSource{
			{Kind: documents.StartHereFromWorkspace},
			{Kind: documents.StartHereFromGroup, ID: group, Name: "Design"},
		}, pages[0].From)
		assert.Equal(t, []documents.StartHereSource{
			{Kind: documents.StartHereFromProject, ID: project, Name: "Apollo", Slug: "apollo"},
		}, pages[1].From)
		assert.NotNil(t, pages[1].Labels)
	})

	t.Run("at most 100 pages, a later list still naming one of them", func(t *testing.T) {
		group := types.NewIDV7Random()
		i, m := getInstance(t)
		rows := m.read.NewRows(columns)
		ids := make([]types.IDV7, 0, documents.MaxHomeStartHere+1)
		for range documents.MaxHomeStartHere + 1 {
			id := types.NewIDV7Random()
			ids = append(ids, id)
			row(rows, "workspace", types.NullIDV7{}, "", "", id)
		}
		row(rows, "group", types.NewNullIDV7FromIDV7(&group), "Design", "", ids[0])
		m.read.ExpectQuery("-- name: SelectHomeStartHere").WithArgs(anyArgs(8)...).WillReturnRows(rows)
		m.labels.EXPECT().DocumentsLabels(mock.Anything, ids[:documents.MaxHomeStartHere]).
			Return(map[types.IDV7][]labels.Label{}, nil)

		pages, err := i.HomeStartHere(t.Context(), ws, viewer)
		require.NoError(t, err)
		require.Len(t, pages, documents.MaxHomeStartHere)
		assert.Len(t, pages[0].From, 2)
	})
}

// anyArgs are n arguments matching anything.
func anyArgs(n int) []any {
	out := make([]any, n)
	for k := range out {
		out[k] = pgxmock.AnyArg()
	}
	return out
}
