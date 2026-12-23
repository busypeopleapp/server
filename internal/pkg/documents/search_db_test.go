package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_SearchDocuments_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t,
		"20261214145242_add_task_search_and_clear_non_page_document_names.sql",
		"20261223103341_drop_unused_documents_search_indexes.sql",
	)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	ws := types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Search', $2)`, ws, ws.String())
	page := func(name, text string) {
		t.Helper()
		doc, version, block := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		exec(`INSERT INTO documents (id, workspace, name) VALUES ($1, $2, $3)`, doc, ws, name)
		exec(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, 1, '{}')`, version, doc)
		exec(`INSERT INTO documents_blocks (id, block_type, content, text_content)
			VALUES ($1, 'paragraph', '{}', $2)`, block, text)
		exec(`INSERT INTO documents_versions_blocks (document_version, block_id, block_order)
			VALUES ($1, $2, 0)`, version, block)
	}
	page("Menu", "Déjeuner au jardin")
	page("Notes", "Un dejeuner rapide")
	page("Compte rendu de réunion", "Rien à signaler")
	page("Reunion du lundi", "Ordre du jour")

	search := func(query string) map[string]string {
		t.Helper()
		rows, err := repository.New(tx).SearchDocuments(t.Context(), &repository.SearchDocumentsParams{
			Workspace: ws, Limit: 20, Query: query, AllVisible: true,
		})
		require.NoError(t, err)
		found := make(map[string]string, len(rows))
		for _, r := range rows {
			assert.Positive(t, r.Score, r.Name)
			found[r.Name] = r.Excerpt
		}
		return found
	}

	for _, query := range []string{"dejeuner:*", "déjeuner:*", "déj:*"} {
		t.Run("text, "+query, func(t *testing.T) {
			assert.Equal(t, map[string]string{
				"Menu":  "\x02Déjeuner\x03 au jardin",
				"Notes": "\x02dejeuner\x03 rapide",
			}, search(query))
		})
	}
	for _, query := range []string{"reunion:*", "réunion:*"} {
		t.Run("name, "+query, func(t *testing.T) {
			assert.Equal(t, map[string]string{"Compte rendu de réunion": "", "Reunion du lundi": ""}, search(query))
		})
	}
	t.Run("other words find nothing", func(t *testing.T) {
		assert.Empty(t, search("diner:*"))
	})
}
