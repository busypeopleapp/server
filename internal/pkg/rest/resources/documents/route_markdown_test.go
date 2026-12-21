package documents_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Markdown(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a version is saved from Markdown on its base version", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)
		m.documents.On("SaveMarkdown", mock.Anything, docsModule.SaveMarkdownParams{
			Workspace: wsID, Document: id, Version: 4, Markdown: "# Plan", Actor: &user,
		}).Return(docsModule.Version{ID: types.NewIDV7Random(), Document: id, Version: 5}, nil).Once()

		in := documents.PostVersionInput{
			DocumentID: id, WorkspaceID: wsID, Workspace: ws, Markdown: "# Plan", BaseVersion: 4,
		}
		in.Session.User = user
		res, err := r.HandlePostVersion(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, res.StatusCode)
		out, ok := res.Response.(documents.VersionMetaOutput)
		require.True(t, ok)
		assert.EqualValues(t, 5, out.Version)
	})

	t.Run("Markdown errors are mapped", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			docsModule.ErrVersionConflict: resterrors.PageChanged,
			docsModule.ErrLiveEditing:     resterrors.PageLiveEdited,
			docsModule.ErrInvalidImport:   resterrors.InvalidRequest,
			docsModule.ErrInvalidBlock:    resterrors.InvalidRequest,
		} {
			ws := testhelpers.GetTestWorkspace(t)
			wsID := ws.ID()
			asMember(ws, user)
			r, m := getInstance(t)
			expectPage(m, wsID, id)
			expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)
			m.documents.On("SaveMarkdown", mock.Anything, mock.Anything).Return(docsModule.Version{}, err).Once()

			in := documents.PostVersionInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws, Markdown: "text"}
			in.Session.User = user
			_, gotErr := r.HandlePostVersion(t.Context(), in)
			requireRestError(t, gotErr, typ)
		}
	})

	t.Run("a version reads in Markdown on demand", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		version := types.NewIDV7Random()
		m.documents.On("GetVersion", mock.Anything, version).
			Return(docsModule.Version{ID: version, Document: id, Version: 2}, nil).Once()
		blocks := []docsModule.Block{
			{ID: types.NewIDV7Random(), BlockType: "heading", Content: []byte(
				`{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Goals"}]}`,
			)},
			{ID: types.NewIDV7Random(), BlockType: "paragraph", Content: []byte(
				`{"type":"paragraph","content":[{"type":"text","text":"Ship it."}]}`,
			)},
		}
		m.documents.On("GetVersionBlocks", mock.Anything, version).Return(blocks, nil).Once()
		m.documents.On("WithTaskStates", mock.Anything, wsID, blocks).Return(blocks, nil).Once()
		m.documents.On("MarkdownLinks", mock.Anything, wsID).
			Return(docsModule.LinkBase{Domain: "busypeople.test", Workspace: wsID, ImageWidths: true}, nil).Once()

		in := documents.VersionInput{
			DocumentID: id, VersionID: version, WorkspaceID: wsID, Workspace: ws, Markdown: true,
		}
		in.Session.User = user
		res, err := r.HandleGetVersion(t.Context(), in)
		require.NoError(t, err)
		out, ok := res.Response.(documents.VersionOutput)
		require.True(t, ok)
		require.NotNil(t, out.Markdown)
		assert.Equal(t, "## Goals\n\nShip it.", *out.Markdown)
		assert.NotEmpty(t, out.Content)
	})

	t.Run("a page's threads read in Markdown on demand", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		thread := types.NewIDV7Random()
		live := docsModule.Comment{ID: types.NewIDV7Random(), Thread: thread, Body: types.NewIDV7Random()}
		deleted := docsModule.Comment{
			ID: types.NewIDV7Random(), Thread: thread, Body: types.NewIDV7Random(), DeletedAt: new(time.Now()),
		}
		m.documents.On("Threads", mock.Anything, id).Return([]docsModule.Thread{{
			ID: thread, Anchor: docsModule.AnchorPage, Comments: []docsModule.Comment{live, deleted},
		}}, nil).Once()
		m.documents.On("MarkdownLinks", mock.Anything, wsID).
			Return(docsModule.LinkBase{Domain: "busypeople.test", Workspace: wsID, ImageWidths: true}, nil).Once()
		m.documents.On("LatestContent", mock.Anything, live.Body).Return(json.RawMessage(
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"}],"text":"Agreed"}]}]}`,
		), nil).Once()

		in := documents.ThreadsInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws, Markdown: true}
		in.Session.User = user
		res, err := r.HandleGetThreads(t.Context(), in)
		require.NoError(t, err)
		out, ok := res.Response.(documents.ThreadsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		require.Len(t, out.List[0].Comments, 2)
		require.NotNil(t, out.List[0].Comments[0].Markdown)
		assert.Equal(t, "**Agreed**", *out.List[0].Comments[0].Markdown)
		assert.Nil(t, out.List[0].Comments[1].Markdown, "a deleted comment has no Markdown")
	})

	t.Run("a page's threads carry no Markdown unless asked", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		c := docsModule.Comment{ID: types.NewIDV7Random(), Thread: types.NewIDV7Random(), Body: types.NewIDV7Random()}
		m.documents.On("Threads", mock.Anything, id).Return([]docsModule.Thread{{
			ID: c.Thread, Anchor: docsModule.AnchorPage, Comments: []docsModule.Comment{c},
		}}, nil).Once()
		m.documents.On("LatestContent", mock.Anything, c.Body).
			Return(json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`), nil).Once()

		in := documents.ThreadsInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		res, err := r.HandleGetThreads(t.Context(), in)
		require.NoError(t, err)
		out, ok := res.Response.(documents.ThreadsOutput)
		require.True(t, ok)
		require.Len(t, out.List[0].Comments, 1)
		assert.Nil(t, out.List[0].Comments[0].Markdown)
		m.documents.AssertNotCalled(t, "MarkdownLinks", mock.Anything, mock.Anything)
	})

	t.Run("a comment is written in Markdown", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		m.documents.On("Allowed", mock.Anything, wsID, mock.Anything).Return(nil).Once()
		body := []docsModule.NewBlock{{BlockType: "paragraph", Content: json.RawMessage(`{"type":"paragraph"}`)}}
		m.documents.On("MarkdownBlocks", mock.Anything, wsID, "**Agreed**").Return(body, nil).Once()
		thread := types.NewIDV7Random()
		m.documents.On("Reply", mock.Anything, wsID, id, thread, body, &user).
			Return(docsModule.Comment{}, docsModule.ErrNoSuchThread).Once()

		in := documents.PostCommentInput{
			WorkspaceID: wsID, Workspace: ws, DocumentID: id, ThreadID: thread, Markdown: "**Agreed**",
		}
		in.Session.User = user
		_, err := r.HandlePostComment(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a comment whose Markdown shows nothing is a 422", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		m.documents.On("Allowed", mock.Anything, wsID, mock.Anything).Return(nil).Once()
		m.documents.On("MarkdownBlocks", mock.Anything, wsID, "  ").Return(nil, nil).Once()

		in := documents.PostThreadInput{WorkspaceID: wsID, Workspace: ws, DocumentID: id, Markdown: "  "}
		in.Session.User = user
		_, err := r.HandlePostThread(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "markdown")
	})
}
