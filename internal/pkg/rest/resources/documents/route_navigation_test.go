package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Navigation(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("favorites the caller no longer sees are left out", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		seen, hidden := types.NewIDV7Random(), types.NewIDV7Random()
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("Favorites", mock.Anything, wsID, user).Return([]docsModule.Document{
			{ID: seen, Workspace: wsID, Profile: docsModule.ProfilePage},
			{ID: hidden, Workspace: wsID, Profile: docsModule.ProfilePage},
		}, nil).Once()
		m.documents.On("DocumentLevels", mock.Anything, wsID, mock.Anything, mock.Anything).
			Return(map[types.IDV7]docsModule.Level{seen: docsModule.LevelView}, nil).Once()

		in := documents.WorkspaceDocumentsInput{}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandleGetFavorites(t.Context(), in)
		require.NoError(t, err)
		out := resp.Response.(documents.ListOutput)
		require.Len(t, out.List, 1)
		assert.Equal(t, seen, out.List[0].ID)
	})

	t.Run("the trash lists only what the caller manages", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		mine, theirs, folder := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("Trashed", mock.Anything, wsID).Return(docsModule.TrashedItems{
			Documents: []docsModule.Document{{ID: mine, Workspace: wsID}, {ID: theirs, Workspace: wsID}},
			Folders:   []docsModule.Folder{{ID: folder}},
		}, nil).Once()
		m.documents.On("DocumentLevels", mock.Anything, wsID, mock.Anything, mock.Anything).
			Return(map[types.IDV7]docsModule.Level{mine: docsModule.LevelManage, theirs: docsModule.LevelEdit}, nil).
			Once()
		m.documents.On("FolderLevels", mock.Anything, wsID, mock.Anything, []types.IDV7{folder}).
			Return(map[types.IDV7]docsModule.Level{folder: docsModule.LevelView}, nil).Once()

		in := documents.WorkspaceDocumentsInput{}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandleGetTrash(t.Context(), in)
		require.NoError(t, err)
		out := resp.Response.(documents.TrashOutput)
		require.Len(t, out.Documents, 1)
		assert.Equal(t, mine, out.Documents[0].ID)
		assert.Empty(t, out.Folders)
	})
}

func Test_Resource_PurgeTrash(t *testing.T) {
	user := types.NewIDV7Random()
	mine, theirs, myFolder, theirFolder, unknown := types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	expectTrash := func(m *mocks, wsID types.IDV7) {
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("Trashed", mock.Anything, wsID).Return(docsModule.TrashedItems{
			Documents: []docsModule.Document{{ID: mine, Workspace: wsID}, {ID: theirs, Workspace: wsID}},
			Folders:   []docsModule.Folder{{ID: myFolder}, {ID: theirFolder}},
		}, nil).Once()
		m.documents.On("DocumentLevels", mock.Anything, wsID, mock.Anything, mock.Anything).
			Return(map[types.IDV7]docsModule.Level{mine: docsModule.LevelManage, theirs: docsModule.LevelEdit}, nil).
			Once()
		m.documents.On("FolderLevels", mock.Anything, wsID, mock.Anything, []types.IDV7{myFolder, theirFolder}).
			Return(map[types.IDV7]docsModule.Level{myFolder: docsModule.LevelManage, theirFolder: docsModule.LevelView}, nil).
			Once()
	}

	t.Run("all deletes what the caller manages", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectTrash(m, wsID)
		m.documents.On("PurgeItems", mock.Anything, wsID, []types.IDV7{mine}, []types.IDV7{myFolder}, &user).
			Return(docsModule.PurgedItems{Documents: []types.IDV7{mine}, Folders: []types.IDV7{myFolder}}, nil).Once()

		in := documents.PurgeTrashInput{All: true}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandlePurgeTrash(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.PurgedTrashOutput)
		require.True(t, ok)
		assert.Equal(t, []types.IDV7{mine}, out.Documents)
		assert.Equal(t, []types.IDV7{myFolder}, out.Folders)
		assert.Empty(t, out.Skipped)
		assert.False(t, out.More)
	})

	t.Run("listed items the caller cannot delete are skipped with why", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectTrash(m, wsID)
		m.documents.On("PurgeItems", mock.Anything, wsID, []types.IDV7{mine}, []types.IDV7(nil), &user).
			Return(docsModule.PurgedItems{Documents: []types.IDV7{mine}}, nil).Once()

		in := documents.PurgeTrashInput{
			Documents: []types.IDV7{mine, theirs, unknown},
			Folders:   []types.IDV7{theirFolder},
		}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		resp, err := r.HandlePurgeTrash(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.PurgedTrashOutput)
		require.True(t, ok)
		assert.Equal(t, []types.IDV7{mine}, out.Documents)
		assert.ElementsMatch(t, []documents.SkippedItemOutput{
			{ID: theirs, Kind: "page", Reason: "not_allowed"},
			{ID: unknown, Kind: "page", Reason: "not_trashed"},
			{ID: theirFolder, Kind: "folder", Reason: "not_allowed"},
		}, out.Skipped)
	})

	t.Run("nothing to delete is a 400", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		in := documents.PurgeTrashInput{}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePurgeTrash(t.Context(), in)
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}

func Test_Resource_CreateFromTemplate(t *testing.T) {
	user, template, folder := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a template the caller cannot view is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil)
		m.documents.On("FolderLevels", mock.Anything, wsID, mock.Anything, []types.IDV7{folder}).
			Return(map[types.IDV7]docsModule.Level{folder: docsModule.LevelEdit}, nil).Once()
		m.documents.On("Get", mock.Anything, template).
			Return(docsModule.Document{ID: template, Workspace: wsID, Profile: docsModule.ProfilePage}, nil).Once()
		expectDocumentLevel(m, wsID, template, docsModule.LevelNone)

		in := documents.PostDocumentInput{
			Folder: types.NewNullIDV7FromIDV7(&folder), Name: "Spec", Template: types.NewNullIDV7FromIDV7(&template),
		}
		in.WorkspaceID, in.Workspace, in.Session.User = wsID, ws, user
		_, err := r.HandlePostDocument(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})
}
