package repository_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestSelectDocumentsTodoTask_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	me := s.user()
	ws := s.workspace(me)
	p := s.project(ws, "Release", false, me)
	task, other := types.NewIDV7Random(), types.NewIDV7Random()
	for n, id := range []types.IDV7{task, other} {
		s.exec(`INSERT INTO tasks (id, project, workspace, number, name, position) VALUES ($1, $2, $3, $4, 'T', $5)`,
			id, p, ws, n+1, n)
	}
	// page adds a page linked to task, whose versions hold these blocks,
	// one version each.
	page := func(name string, versions ...string) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile, restricted, created_by)
			VALUES ($1, $2, $3, 'page', FALSE, $4)`, id, name, ws, me)
		s.exec(`INSERT INTO documents_tasks (document, task) VALUES ($1, $2)`, id, task)
		for n, block := range versions {
			version, blockID := types.NewIDV7Random(), types.NewIDV7Random()
			s.exec(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, $3, '{}')`,
				version, id, n+1)
			s.exec(
				`INSERT INTO documents_blocks (id, block_type, content) VALUES ($1, 'paragraph', $2)`,
				blockID,
				block,
			)
			s.exec(`INSERT INTO documents_versions_blocks (document_version, block_id, block_order) VALUES ($1, $2, 0)`,
				version, blockID)
		}
		return id
	}
	todo := func(id types.IDV7) string {
		return `{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false,"task":"` + id.String() +
			`"},"content":[{"type":"paragraph"}]}]}`
	}
	nested := `{"type":"callout","content":[` + todo(task) + `]}`
	direct := page("Direct", todo(task))
	inCallout := page("In a callout", nested)
	page("Gone since", todo(task), `{"type":"paragraph"}`)
	page("Another task", todo(other))
	page("Linked by hand", `{"type":"paragraph"}`)

	rows, err := repository.New(tx).SelectDocuments(t.Context(), &repository.SelectDocumentsParams{
		Workspace: ws, Limit: 10, TodoTask: types.NewNullIDV7FromIDV7(&task), AllVisible: true,
	})
	require.NoError(t, err)
	got := make([]types.IDV7, 0, len(rows))
	for _, r := range rows {
		got = append(got, r.ID)
	}
	assert.Equal(t, []types.IDV7{direct, inCallout}, got, "the current version's to-dos, at any depth")
}
