package documents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Comments(t *testing.T) {
	user, id, commentID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	other := types.NewIDV7Random()

	t.Run("only its author edits a comment", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelManage)
		m.documents.On("Comment", mock.Anything, wsID, id, commentID).
			Return(docsModule.Comment{ID: commentID, Author: types.NewNullIDV7FromIDV7(&other)}, nil).Once()

		in := documents.PatchCommentInput{
			WorkspaceID: wsID, Workspace: ws, DocumentID: id, CommentID: commentID,
			Content: json.RawMessage(`{"type":"doc","content":[]}`),
		}
		in.Session.User = user
		_, err := r.HandlePatchComment(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("a page manager deletes another's comment", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelManage)
		c := docsModule.Comment{ID: commentID, Author: types.NewNullIDV7FromIDV7(&other)}
		m.documents.On("Comment", mock.Anything, wsID, id, commentID).Return(c, nil).Once()
		m.documents.On("DeleteComment", mock.Anything, wsID, c).Return(nil).Once()

		in := documents.CommentInput{WorkspaceID: wsID, Workspace: ws, DocumentID: id, CommentID: commentID}
		in.Session.User = user
		_, err := r.HandleDeleteComment(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("an integration does not delete another's comment, even as a page manager", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelManage)
		m.documents.On("Comment", mock.Anything, wsID, id, commentID).
			Return(docsModule.Comment{ID: commentID, Author: types.NewNullIDV7FromIDV7(&other)}, nil).Once()

		in := documents.CommentInput{WorkspaceID: wsID, Workspace: ws, DocumentID: id, CommentID: commentID}
		in.Session.User = user
		_, err := r.HandleDeleteComment(integrations.WithAccess(t.Context(), integrations.Access{}), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("a commenter cannot delete another's comment", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		m.documents.On("Comment", mock.Anything, wsID, id, commentID).
			Return(docsModule.Comment{ID: commentID, Author: types.NewNullIDV7FromIDV7(&other)}, nil).Once()

		in := documents.CommentInput{WorkspaceID: wsID, Workspace: ws, DocumentID: id, CommentID: commentID}
		in.Session.User = user
		_, err := r.HandleDeleteComment(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an unknown thread is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		thread := types.NewIDV7Random()
		m.documents.On("ResolveThread", mock.Anything, wsID, id, thread, true, &user).
			Return(docsModule.Thread{}, docsModule.ErrNoSuchThread).Once()

		in := documents.ThreadInput{WorkspaceID: wsID, Workspace: ws, DocumentID: id, ThreadID: thread}
		in.Session.User = user
		_, err := r.HandleResolveThread(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a commenter reacts to a comment; a wrong emoji is a 422", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		for range 3 {
			expectPage(m, wsID, id)
			expectDocumentLevel(m, wsID, id, docsModule.LevelComment)
		}
		c := docsModule.Comment{ID: commentID, Author: types.NewNullIDV7FromIDV7(&other)}
		m.documents.On("Comment", mock.Anything, wsID, id, commentID).Return(c, nil)
		m.documents.On("AddCommentReaction", mock.Anything, wsID, c, "👍", user).Return(nil).Once()
		m.documents.On("AddCommentReaction", mock.Anything, wsID, c, "👍👍", user).
			Return(docsModule.ErrInvalidEmoji).Once()
		m.documents.On("RemoveCommentReaction", mock.Anything, wsID, c, "👍", user).Return(nil).Once()

		in := documents.CommentReactionInput{
			WorkspaceID: wsID, Workspace: ws, DocumentID: id, CommentID: commentID, Emoji: "👍",
		}
		in.Session.User = user
		_, err := r.HandlePutCommentReaction(t.Context(), in)
		require.NoError(t, err)
		_, err = r.HandleDeleteCommentReaction(t.Context(), in)
		require.NoError(t, err)
		in.Emoji = "👍👍"
		_, err = r.HandlePutCommentReaction(t.Context(), in)
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}
