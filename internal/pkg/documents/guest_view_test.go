package documents_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestGuestContent(t *testing.T) {
	block, file := types.NewIDV7Random().String(), types.NewIDV7Random().String()
	secret := types.NewIDV7Random().String()
	id := `"busypeople.id":"` + block + `"`
	for name, c := range map[string]struct{ in, want string }{
		"text, its comments left out": {
			`{"type":"paragraph","attrs":{` + id + `},"content":[{"type":"text","text":"Hi","marks":[
				{"type":"bold"},{"type":"comment","attrs":{"thread":"` + secret + `"}},
				{"type":"link","attrs":{"href":"https://example.com","class":"x"}}]},
				{"type":"text","text":"!","marks":[{"type":"comment","attrs":{"thread":"` + secret + `"}}]}]}`,
			`{"type":"paragraph","attrs":{` + id + `},"content":[{"type":"text","text":"Hi","marks":[
				{"type":"bold"},{"type":"link","attrs":{"href":"https://example.com"}}]},{"type":"text","text":"!"}]}`,
		},
		"mentions keep their kind, at any depth": {
			`{"type":"callout","attrs":{` + id + `,"variant":"info"},"content":[{"type":"paragraph","content":[
				{"type":"mention","attrs":{"kind":"member","id":"` + secret + `"}},
				{"type":"dateMention","attrs":{"date":"2026-12-24","remind":true}},
				{"type":"customEmoji","attrs":{"shortcode":"party"}}]}]}`,
			`{"type":"callout","attrs":{` + id + `,"variant":"info"},"content":[{"type":"paragraph","content":[
				{"type":"mention","attrs":{"kind":"member"}},{"type":"dateMention","attrs":{"date":"2026-12-24"}},
				{"type":"customEmoji","attrs":{"shortcode":"party"}}]}]}`,
		},
		"a to-do without its task": {
			`{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true,"task":"` + secret + `"},
				"content":[{"type":"paragraph"}]}]}`,
			`{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph"}]}]}`,
		},
		"a page link": {
			`{"type":"pageLink","attrs":{` + id + `,"document":"` + secret + `"}}`,
			`{"type":"pageLink","attrs":{` + id + `}}`,
		},
		"a quoted message": {
			`{"type":"messageQuote","attrs":{"chat":"` + secret + `","message":"` + secret + `"}}`, `{"type":"messageQuote"}`,
		},
		"an event card": {
			`{"type":"eventCard","attrs":{"event":"` + secret + `","occurrence":"2026-12-24T09:00:00Z"}}`,
			`{"type":"eventCard"}`,
		},
		"a widget": {
			`{"type":"widget","attrs":{"kind":"task.card","title":"Work","target":"` + secret + `","config":{"a":"` +
				secret + `"}}}`,
			`{"type":"widget","attrs":{"kind":"task.card","title":"Work","config":{}}}`,
		},
		"its files": {
			`{"type":"image","attrs":{"busypeople.file":"` + file + `","width":10,"height":20}}`,
			`{"type":"image","attrs":{"busypeople.file":"` + file + `","width":10,"height":20}}`,
		},
		"an attribute nobody decided to show": {
			`{"type":"heading","attrs":{"level":2,"added":"` + secret + `"}}`, `{"type":"heading","attrs":{"level":2}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := documents.GuestContent([]documents.Block{{Content: []byte(c.in)}})
			require.NoError(t, err)
			assert.JSONEq(t, `{"type":"doc","content":[`+c.want+`]}`, string(got))
			assert.NotContains(t, string(got), secret)
		})
	}

	got, err := documents.GuestContent([]documents.Block{
		{Content: []byte(`{"type":"added","attrs":{"id":"` + secret + `"}}`)},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"doc","content":[]}`, string(got), "a node nobody decided to show")
	got, err = documents.GuestContent(nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"doc","content":[]}`, string(got))
	_, err = documents.GuestContent([]documents.Block{{Content: []byte(`nope`)}})
	require.Error(t, err)
}

func Test_GuestPageHasFile_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := t.Context()
	insert := func(query string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	ws, page := types.NewIDV7Random(), types.NewIDV7Random()
	old, kept := types.NewIDV7Random(), types.NewIDV7Random()
	insert(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	insert(`INSERT INTO documents (id, workspace, profile, name) VALUES ($1, $2, 'page', 'Contract')`, page, ws)
	storage := types.NewIDV7Random()
	insert(`INSERT INTO storages (id, name, type) VALUES ($1, $2, 'local')`, storage, storage.String())
	for n, f := range []types.IDV7{old, kept} {
		insert(`INSERT INTO files (id, workspace, storage, path, name, mime_type, size_bytes)
			VALUES ($1, $2, $3, $4, 'a.png', 'image/png', 1)`, f, ws, storage, f.String())
		block, version := types.NewIDV7Random(), types.NewIDV7Random()
		insert(
			`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, $3, '{}')`,
			version,
			page,
			n+1,
		)
		insert(`INSERT INTO documents_blocks (id, block_type, content) VALUES ($1, 'image', '{"type":"image"}')`, block)
		insert(`INSERT INTO documents_versions_blocks (document_version, block_id, block_order) VALUES ($1, $2, 1)`,
			version, block)
		insert(`INSERT INTO documents_blocks_files (block, file) VALUES ($1, $2)`, block, f)
	}
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	m.wsSettings.On("Bool", mock.Anything, mock.Anything, documents.WorkspaceEnabled).Return(true, nil)

	for f, want := range map[types.IDV7]bool{old: false, kept: true, types.NewIDV7Random(): false} {
		has, err := i.GuestPageHasFile(ctx, ws, page, f)
		require.NoError(t, err)
		assert.Equal(t, want, has)
	}
	got, err := i.GuestPage(ctx, ws, page)
	require.NoError(t, err)
	assert.Equal(t, "Contract", got.Name)
	assert.Equal(t, int32(2), got.Version)
	assert.WithinDuration(t, time.Now(), got.SavedAt, time.Hour)
	var doc struct {
		Content []json.RawMessage `json:"content"`
	}
	require.NoError(t, json.Unmarshal(got.Content, &doc))
	assert.Len(t, doc.Content, 1)

	_, err = i.GuestPage(ctx, types.NewIDV7Random(), page)
	require.ErrorIs(t, err, documents.ErrNoSuchDocument, "another workspace's")
	insert(`UPDATE documents SET trashed_at = NOW() WHERE id = $1`, page)
	_, err = i.GuestPageVersion(ctx, ws, page)
	require.ErrorIs(t, err, documents.ErrNoSuchDocument)
}

func TestInstance_GuestPage_Off(t *testing.T) {
	i, m := getInstance(t)
	m.wsSettings.On("Bool", mock.Anything, mock.Anything, documents.WorkspaceEnabled).Return(false, nil)
	_, err := i.GuestPage(t.Context(), types.NewIDV7Random(), types.NewIDV7Random())
	require.ErrorIs(t, err, documents.ErrDisabled)
}
