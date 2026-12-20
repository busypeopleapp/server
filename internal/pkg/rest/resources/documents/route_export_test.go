package documents_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/renders"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Export(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()
	content := json.RawMessage(
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}`,
	)
	page := types.NewIDV7Random().String()

	t.Run("Markdown is the blocks' renditions under the name", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceExports).Return(nil).Once()
		m.documents.On("LatestContent", mock.Anything, id).Return(json.RawMessage(
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]},`+
				`{"type":"pageLink","attrs":{"document":"`+page+`"}}]}`,
		), nil).Once()
		m.documents.On("Limit", mock.Anything, wsID, docsModule.WorkspaceExportMaxMB).Return(int64(50), nil).Once()
		m.documents.On("LinkBase", mock.Anything, wsID).
			Return(docsModule.LinkBase{Domain: "bp.example", Workspace: wsID}, nil).Once()

		in := documents.ExportInput{DocumentID: id, Format: "markdown"}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandleExport(t.Context(), in)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		assert.Equal(
			t,
			"# Spec\n\nHello\n\n[#page](x-busypeople:page:bp.example:"+wsID.String()+":"+page+")\n",
			string(body),
		)
		assert.Equal(t, "attachment; filename*=UTF-8''Spec.md", resp.Headers.Get("Content-Disposition"))
	})

	t.Run("HTML comes as a page", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceExports).Return(nil).Once()
		m.documents.On("LatestContent", mock.Anything, id).Return(content, nil).Once()
		m.documents.On("Limit", mock.Anything, wsID, docsModule.WorkspaceExportMaxMB).Return(int64(50), nil).Once()

		in := documents.ExportInput{DocumentID: id, Format: "html"}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandleExport(t.Context(), in)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(body), "<p>Hello</p>")
		assert.Equal(t, "text/html; charset=utf-8", resp.ContentType)
		assert.Contains(t, resp.Headers.Get("Content-Security-Policy"), "sandbox")
	})

	for format, want := range map[string][2]string{
		"markdown": {"text/plain; charset=utf-8", "inline; filename*=UTF-8''Spec.md"},
		"html":     {"text/html; charset=utf-8", "inline; filename*=UTF-8''Spec.html"},
		"docx": {
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			"attachment; filename*=UTF-8''Spec.docx",
		},
	} {
		t.Run("inline, "+format+" is served for the browser to show", func(t *testing.T) {
			ws := testhelpers.GetTestWorkspace(t)
			wsID := ws.ID()
			asMember(ws, user)
			r, m := getInstance(t)
			expectPage(m, wsID, id)
			expectDocumentLevel(m, wsID, id, docsModule.LevelView)
			m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceExports).Return(nil).Once()
			m.documents.On("LatestContent", mock.Anything, id).Return(content, nil).Once()
			m.documents.On("Limit", mock.Anything, wsID, docsModule.WorkspaceExportMaxMB).Return(int64(50), nil).Once()
			m.documents.On("LinkBase", mock.Anything, wsID).Return(docsModule.LinkBase{}, nil).Maybe()

			in := documents.ExportInput{DocumentID: id, Format: format, Inline: true}
			in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
			resp, err := r.HandleExport(t.Context(), in)
			require.NoError(t, err)
			assert.Equal(t, want[0], resp.ContentType)
			assert.Equal(t, want[1], resp.Headers.Get("Content-Disposition"))
			assert.Equal(t, "nosniff", resp.Headers.Get("X-Content-Type-Options"))
		})
	}

	t.Run("exports turned off are refused", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceExports).
			Return(docsModule.ErrNotAllowed).Once()

		in := documents.ExportInput{DocumentID: id, Format: "html"}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandleExport(t.Context(), in)
		requireRestError(t, err, resterrors.PlanLimit)
	})

	t.Run("PDF without a converter is a 501", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		r, m := getInstance(t)
		m.pdf.On("Enabled", mock.Anything).Return(false).Once()

		in := documents.ExportInput{DocumentID: id, Format: "pdf"}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		_, err := r.HandleExport(t.Context(), in)
		requireRestError(t, err, resterrors.NoPDF)
	})

	t.Run("diagrams are drawn, a placeholder without mermaid-cli, their source when refused", func(t *testing.T) {
		diagrams := json.RawMessage(`{"type":"doc","content":[
			{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD"}},
			{"type":"diagram","attrs":{"kind":"mermaid","source":"pie"}},
			{"type":"diagram","attrs":{"kind":"mermaid","source":"bad"}}]}`)
		var drawn bytes.Buffer
		require.NoError(t, png.Encode(&drawn, image.NewGray(image.Rect(0, 0, 300, 100))))
		for name, c := range map[string]struct {
			setup func(m *mocks)
			want  []string
		}{
			"drawn": {
				setup: func(m *mocks) {
					m.renders.On("Render", mock.Anything, renders.Request{Kind: renders.KindMermaid, Source: "graph TD"}).Return(drawn.Bytes(), nil).Once()
					m.renders.On("Render", mock.Anything, renders.Request{Kind: renders.KindMermaid, Source: "pie"}).Return(drawn.Bytes(), nil).Once()
					m.renders.On("Render", mock.Anything, renders.Request{Kind: renders.KindMermaid, Source: "bad"}).Return(nil, renders.ErrRender).Once()
				},
				want: []string{`width="150"`, "<pre><code>bad</code></pre>"},
			},
			"unavailable": {
				setup: func(m *mocks) {
					m.renders.On("Render", mock.Anything, renders.Request{Kind: renders.KindMermaid, Source: "graph TD"}).Return(nil, renders.ErrUnavailable).Once()
				},
				want: []string{`<img alt="" width=`},
			},
		} {
			t.Run(name, func(t *testing.T) {
				ws := testhelpers.GetTestWorkspace(t)
				wsID := ws.ID()
				asMember(ws, user)
				r, m := getInstance(t)
				expectPage(m, wsID, id)
				expectDocumentLevel(m, wsID, id, docsModule.LevelView)
				m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceExports).Return(nil).Once()
				m.documents.On("LatestContent", mock.Anything, id).Return(diagrams, nil).Once()
				m.documents.On("Limit", mock.Anything, wsID, docsModule.WorkspaceExportMaxMB).
					Return(int64(50), nil).
					Once()
				c.setup(m)

				in := documents.ExportInput{DocumentID: id, Format: "html"}
				in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
				resp, err := r.HandleExport(t.Context(), in)
				require.NoError(t, err)
				body, _ := io.ReadAll(resp.Body)
				for _, want := range c.want {
					assert.Contains(t, string(body), want)
				}
				if name == "unavailable" {
					assert.Equal(t, 3, strings.Count(string(body), "<img "), "every diagram gets the placeholder")
				}
			})
		}
	})
}

func Test_Resource_ExportImages(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()
	small, wide, foreign := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	image := func(file types.IDV7) string {
		return `{"type":"image","attrs":{"busypeople.file":"` + file.String() + `","alt":"pic` + file.String()[:4] +
			`","width":800,"height":400}}`
	}
	emojiPara := `{"type":"paragraph","content":[{"type":"customEmoji","attrs":{"shortcode":"party"}},` +
		`{"type":"customEmoji","attrs":{"shortcode":"gone"}}]}`
	content := json.RawMessage(
		`{"type":"doc","content":[` + image(small) + `,` + image(wide) + `,` + image(foreign) + `,` + emojiPara + `]}`,
	)

	ws := testhelpers.GetTestWorkspace(t)
	wsID := ws.ID()
	asMember(ws, user)
	r, m := getInstance(t)
	expectPage(m, wsID, id)
	expectDocumentLevel(m, wsID, id, docsModule.LevelView)
	m.documents.On("Allowed", mock.Anything, wsID, docsModule.WorkspaceExports).Return(nil).Once()
	m.documents.On("LatestContent", mock.Anything, id).Return(content, nil).Once()
	m.documents.On("Limit", mock.Anything, wsID, docsModule.WorkspaceExportMaxMB).Return(int64(50), nil).Once()

	// A small PNG embeds as it is.
	smallFile := files.FromDB(&repository.File{
		ID: small, Workspace: wsID, MimeType: "image/png", SizeBytes: 4, Status: repository.FileStatusReady,
	})
	m.files.On("Get", mock.Anything, small).Return(smallFile, nil).Once()
	m.files.On("GetVariants", mock.Anything, small).Return([]*files.Variant{}, nil).Once()
	m.files.On("GetContent", mock.Anything, smallFile).Return(io.NopCloser(strings.NewReader("PNG1")), nil).Once()
	// A wide original gives way to its rendition.
	wideFile := files.FromDB(&repository.File{
		ID: wide, Workspace: wsID, MimeType: "image/jpeg", SizeBytes: 3 << 20, Status: repository.FileStatusReady,
		Width: db.FromInt4(4000), Height: db.FromInt4(2000),
	})
	thumb := files.VariantFromDB(
		&repository.FilesVariant{File: wide, Width: 1600, MimeType: "image/jpeg", SizeBytes: 5},
	)
	m.files.On("Get", mock.Anything, wide).Return(wideFile, nil).Once()
	m.files.On("GetVariants", mock.Anything, wide).Return([]*files.Variant{
		files.VariantFromDB(&repository.FilesVariant{File: wide, Width: 400, MimeType: "image/jpeg", SizeBytes: 2}),
		thumb,
	}, nil).Once()
	m.files.On("GetVariantContent", mock.Anything, wideFile, thumb).
		Return(io.NopCloser(strings.NewReader("JPEG1")), nil).
		Once()
	// A file of another workspace is never read.
	m.files.On("Get", mock.Anything, foreign).Return(files.FromDB(&repository.File{
		ID: foreign, Workspace: types.NewIDV7Random(), MimeType: "image/png", Status: repository.FileStatusReady,
	}), nil).Once()

	// A live custom emoji is drawn; another emoji of the workspace is not
	// read, and a deleted one stays its shortcode.
	party, unused := types.NewIDV7Random(), types.NewIDV7Random()
	m.emoji.On("List", mock.Anything, wsID).Return([]customemoji.Emoji{
		{Shortcode: "party", File: party}, {Shortcode: "unused", File: unused},
	}, nil).Once()
	partyFile := files.FromDB(&repository.File{
		ID:        party,
		Workspace: wsID,
		MimeType:  "image/png",
		SizeBytes: 3,
		Status:    repository.FileStatusReady,
		Emoji:     true,
	})
	m.files.On("Get", mock.Anything, party).Return(partyFile, nil).Once()
	m.files.On("GetContent", mock.Anything, partyFile).Return(io.NopCloser(strings.NewReader("EMO")), nil).Once()

	in := documents.ExportInput{DocumentID: id, Format: "html"}
	in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
	resp, err := r.HandleExport(t.Context(), in)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	assert.Contains(t, s, `<img class="emoji" alt=":party:" title=":party:" src="data:image/png;base64,RU1P">:gone:`)
	assert.Contains(t, s, `src="data:image/png;base64,UE5HMQ=="`)
	assert.Contains(t, s, `src="data:image/jpeg;base64,SlBFRzE="`)
	assert.Contains(t, s, `<div class="embed"><strong>Image</strong>pic`+foreign.String()[:4])
}
