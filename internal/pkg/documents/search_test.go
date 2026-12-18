package documents_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Search(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("words become prefix terms, punctuation splits them", func(t *testing.T) {
		i, m := getInstance(t)
		doc := types.NewIDV7Random()
		columns := append(append([]string{}, documentRowColumns...), "score", "excerpt", "full_count")
		m.read.ExpectQuery("-- name: SearchDocuments").
			WithArgs(ws, int32(20), int32(0), "ship:* & it:* & s:* & été:*", []types.IDV7(nil), []types.IDV7(nil), []byte(nil), true, []types.IDV7(nil), types.IDV7{},
				[]types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil)).
			WillReturnRows(pgxmock.NewRows(columns).
				AddRow(append(docRow{ID: doc, Workspace: ws, Name: "Ship"}.values(), float32(0.5), "we \x02ship\x03",
					int64(1))...))

		results, total, err := i.Search(t.Context(), documents.SearchParams{
			Workspace: ws, Query: "Ship it's! Été", Limit: 20,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, results, 1)
		assert.Equal(t, "we \x02ship\x03", results[0].Excerpt)
	})

	t.Run("a query without words is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		_, _, err := i.Search(t.Context(), documents.SearchParams{Workspace: ws, Query: " !? "})
		require.ErrorIs(t, err, documents.ErrInvalidSearch)
	})
}
