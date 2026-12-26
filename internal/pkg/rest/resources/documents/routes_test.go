package documents_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func requireRestError(t *testing.T, err error, typ resterrors.ErrorType) {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, typ, restErr.Type)
}

// asMember makes the user a member of the workspace, not an admin.
func asMember(ws *wsMocks.Workspace, user types.IDV7) {
	ws.On("IsAdmin", mock.Anything, user).Return(false, nil).Maybe()
}

// expectDocumentLevel stages the caller's level on one document.
func expectDocumentLevel(m *mocks, ws, id types.IDV7, level docsModule.Level) {
	m.documents.On("DocumentLevels", mock.Anything, ws, mock.Anything,
		mock.MatchedBy(func(d []docsModule.Document) bool { return len(d) == 1 && d[0].ID == id }),
	).Return(map[types.IDV7]docsModule.Level{id: level}, nil).Once()
}

// expectFolderLevel stages the caller's level on one folder.
func expectFolderLevel(m *mocks, ws, id types.IDV7, level docsModule.Level) {
	m.documents.On("FolderLevels", mock.Anything, ws, mock.Anything, []types.IDV7{id}).
		Return(map[types.IDV7]docsModule.Level{id: level}, nil).Once()
}

// expectPage stages a page of the workspace, with the documents base.
func expectPage(m *mocks, ws, id types.IDV7) {
	m.documents.On("Get", mock.Anything, id).
		Return(docsModule.Document{ID: id, Workspace: ws, Profile: docsModule.ProfilePage, Name: "Spec"}, nil).
		Once()
	m.documents.On("RequireEnabled", mock.Anything, ws).Return(nil).Once()
}

func Test_Resource_Tree(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("lists what the caller views", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		projects, hiddenFolder := types.NewIDV7Random(), types.NewIDV7Random()
		linked, hiddenPage := types.NewIDV7Random(), types.NewIDV7Random()
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("Children", mock.Anything, wsID, types.NullIDV7{}).Return(
			[]docsModule.Folder{
				{ID: projects, Name: "projects", System: docsModule.FolderProjects},
				{ID: hiddenFolder, Name: "HR"},
			},
			[]docsModule.TreeDocument{
				{ID: linked, Name: "Spec", Profile: docsModule.ProfilePage, IsLink: true},
				{ID: hiddenPage, Name: "Salaries", Profile: docsModule.ProfilePage},
			},
			nil).
			Once()
		m.documents.On("FolderLevels", mock.Anything, wsID, docsModule.Viewer{User: user},
			[]types.IDV7{projects, hiddenFolder}).
			Return(map[types.IDV7]docsModule.Level{projects: docsModule.LevelView}, nil).Once()
		m.documents.On("DocumentLevels", mock.Anything, wsID, docsModule.Viewer{User: user}, mock.Anything).
			Return(map[types.IDV7]docsModule.Level{linked: docsModule.LevelEdit}, nil).Once()

		in := documents.TreeInput{WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		resp, err := r.HandleGetTree(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.TreeOutput)
		require.True(t, ok)
		require.Len(t, out.Folders, 1)
		assert.Equal(t, "projects", out.Folders[0].System)
		assert.Equal(t, "view", out.Folders[0].Access)
		require.Len(t, out.Documents, 1)
		assert.True(t, out.Documents[0].IsLink)
		assert.Equal(t, "edit", out.Documents[0].Access)
	})

	t.Run("a folder the caller cannot view is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		folder := types.NewIDV7Random()
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		expectFolderLevel(m, wsID, folder, docsModule.LevelNone)

		in := documents.TreeInput{WorkspaceID: wsID, Workspace: ws, Folder: types.NewNullIDV7FromIDV7(&folder)}
		in.Session.User = user
		_, err := r.HandleGetTree(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("without the documents base", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(docsModule.ErrDisabled).Once()

		_, err := r.HandleGetTree(t.Context(), documents.TreeInput{WorkspaceID: wsID, Workspace: ws})
		requireRestError(t, err, resterrors.Forbidden)
	})
}

func Test_Resource_Documents(t *testing.T) {
	user, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a page comes with its owners, links and the caller's level", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		project := types.NewIDV7Random()
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)
		m.documents.On("Owners", mock.Anything, id).Return([]types.IDV7{user}, nil).Once()
		m.documents.On("Links", mock.Anything, id).
			Return(docsModule.DocumentLinks{Projects: []types.IDV7{project}}, nil).
			Once()
		live := docsModule.LiveWriting{Version: 4, Writer: types.NewIDV7Random(), ExpiresAt: time.Now()}
		m.documents.On("LiveWriting", mock.Anything, id).Return(&live, nil).Once()

		in := documents.DocumentInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		resp, err := r.HandleGetDocument(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.DocumentDetailsOutput)
		require.True(t, ok)
		assert.Equal(t, []types.IDV7{user}, out.Owners)
		assert.Equal(t, []types.IDV7{project}, out.Projects)
		assert.Equal(t, &documents.LiveOutput{Version: 4, Writer: live.Writer, ExpiresAt: live.ExpiresAt}, out.Live)
		assert.Empty(t, out.Folders)
		assert.Equal(t, "view", out.Access)
	})

	t.Run("a page the caller cannot view is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelNone)

		in := documents.DocumentInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		_, err := r.HandleGetDocument(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a viewer cannot rename", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelView)

		in := documents.PatchDocumentInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws, Name: new("New")}
		in.Session.User = user
		_, err := r.HandlePatchDocument(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an editor cannot trash", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)

		in := documents.DocumentInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		_, err := r.HandleDeleteDocument(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("a page of another workspace is a 404", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		m.documents.On("Get", mock.Anything, id).
			Return(docsModule.Document{ID: id, Workspace: types.NewIDV7Random(), Profile: docsModule.ProfilePage}, nil).
			Once()

		_, err := r.HandleGetDocument(
			t.Context(),
			documents.DocumentInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws},
		)
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a description of an archived project cannot change", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		project := types.NewIDV7Random()
		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return(new(time.Now())).Maybe()
		m.projects.On("Get", mock.Anything, project).Return(p, nil).Once()
		m.documents.On("Get", mock.Anything, id).Return(docsModule.Document{
			ID: id, Workspace: wsID, Profile: docsModule.ProfileTaskDescription,
			Project: types.NewNullIDV7FromIDV7(&project),
		}, nil).Once()
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)

		in := documents.PostVersionInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws,
			Content: []byte(`{"type":"doc","content":[]}`)}
		in.Session.User = user
		_, err := r.HandlePostVersion(t.Context(), in)
		requireRestError(t, err, resterrors.ProjectArchived)
	})

	t.Run("invalid content names the block", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)

		in := documents.PostVersionInput{DocumentID: id, WorkspaceID: wsID,
			Workspace: ws, Content: []byte(`{"type":"doc","content":[{"type":"marquee"}]}`)}
		in.Session.User = user
		_, err := r.HandlePostVersion(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidDocumentContent, restErr.Type)
		assert.Contains(t, restErr.Details[0], "marquee")
	})

	t.Run("domain errors are mapped", func(t *testing.T) {
		for err, typ := range map[error]resterrors.ErrorType{
			docsModule.ErrUsedFolderName:      resterrors.Conflict,
			docsModule.ErrSystemFolder:        resterrors.Conflict,
			docsModule.ErrLastOwner:           resterrors.Conflict,
			docsModule.ErrInvalidPosition:     resterrors.InvalidRequest,
			docsModule.ErrQuota:               resterrors.PlanQuota,
			projectsPkg.ErrProjectArchived:    resterrors.ProjectArchived,
			docsModule.ErrNoSuchFolder:        resterrors.NotFound,
			docsModule.ErrInvalidDocumentName: resterrors.InvalidRequest,
			docsModule.ErrInvalidEntry:        resterrors.InvalidRequest,
			docsModule.ErrInvalidPrincipal:    resterrors.InvalidRequest,
			docsModule.ErrTooManyEntries:      resterrors.InvalidRequest,
		} {
			ws := testhelpers.GetTestWorkspace(t)
			wsID := ws.ID()
			r, m := getInstance(t)
			m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
			m.documents.On("CreateFolder", mock.Anything, wsID, types.NullIDV7{}, "F", mock.Anything).
				Return(docsModule.Folder{}, err).Once()

			_, gotErr := r.HandlePostFolder(
				t.Context(),
				documents.PostFolderInput{Name: "F", WorkspaceID: wsID, Workspace: ws},
			)
			requireRestError(t, gotErr, typ)
		}
	})

	t.Run("a created page answers 201, managed by its owner", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("Create", mock.Anything, mock.MatchedBy(func(p docsModule.CreateParams) bool {
			return p.Workspace == wsID && p.Name == "Spec" && *p.Actor == user
		})).Return(docsModule.Document{ID: id, Workspace: wsID, Profile: docsModule.ProfilePage, Name: "Spec"}, nil).Once()
		m.documents.On("Owners", mock.Anything, id).Return([]types.IDV7{user}, nil).Once()
		m.documents.On("Links", mock.Anything, id).Return(docsModule.DocumentLinks{}, nil).Once()
		m.documents.On("LiveWriting", mock.Anything, id).Return(nil, nil).Once()

		in := documents.PostDocumentInput{Name: "Spec", WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		resp, err := r.HandlePostDocument(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(documents.DocumentDetailsOutput)
		require.True(t, ok)
		assert.Equal(t, "manage", out.Access)
	})

	t.Run("creating in a folder needs the edit level on it", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		folder := types.NewIDV7Random()
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		expectFolderLevel(m, wsID, folder, docsModule.LevelComment)

		in := documents.PostDocumentInput{Name: "Spec", WorkspaceID: wsID, Workspace: ws,
			Folder: types.NewNullIDV7FromIDV7(&folder)}
		in.Session.User = user
		_, err := r.HandlePostDocument(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})
}

func Test_Resource_Access(t *testing.T) {
	user, id, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a manager sets a page's access", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelManage)
		m.documents.On("SetDocumentAccess", mock.Anything, wsID, id, true, []docsModule.NewEntry{
			{Principal: docsModule.PrincipalGroup, ID: types.NewNullIDV7FromIDV7(&group), Level: docsModule.LevelEdit},
		}, &user).Return(nil).Once()
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelManage)
		m.documents.On("DocumentAccess", mock.Anything, wsID, id).Return(docsModule.AccessList{
			Restricted: true,
			Entries: []docsModule.Entry{{
				Principal: docsModule.PrincipalGroup,
				ID:        types.NewNullIDV7FromIDV7(&group),
				Level:     docsModule.LevelEdit,
				Source:    docsModule.SourceDirect,
			}},
		}, nil).Once()

		in := documents.PutDocumentAccessInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws, Restricted: true,
			Entries: []documents.AccessEntryInput{
				{Principal: "group", ID: types.NewNullIDV7FromIDV7(&group), Level: "edit"},
			}}
		in.Session.User = user
		resp, err := r.HandlePutDocumentAccess(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.AccessOutput)
		require.True(t, ok)
		assert.True(t, out.Restricted)
		assert.Equal(t, "manage", out.Access)
		require.Len(t, out.Entries, 1)
		assert.Equal(t, "edit", out.Entries[0].Level)
		assert.Empty(t, out.Inherited)
	})

	t.Run("an editor cannot share", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		expectPage(m, wsID, id)
		expectDocumentLevel(m, wsID, id, docsModule.LevelEdit)

		in := documents.PutDocumentAccessInput{DocumentID: id, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		_, err := r.HandlePutDocumentAccess(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("a workspace admin manages a folder", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Maybe()
		r, m := getInstance(t)
		folder := types.NewIDV7Random()
		m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
		m.documents.On("FolderLevels", mock.Anything, wsID, docsModule.Viewer{User: user, Admin: true},
			[]types.IDV7{folder}).
			Return(map[types.IDV7]docsModule.Level{folder: docsModule.LevelManage}, nil).Once()
		m.documents.On("FolderAccess", mock.Anything, wsID, folder).Return(docsModule.AccessList{}, nil).Once()

		in := documents.FolderInput{FolderID: folder, WorkspaceID: wsID, Workspace: ws}
		in.Session.User = user
		resp, err := r.HandleGetFolderAccess(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.AccessOutput)
		require.True(t, ok)
		assert.Equal(t, "manage", out.Access)
		assert.NotNil(t, out.Entries)
	})
}

func Test_Resource_Shared(t *testing.T) {
	user := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	wsID := ws.ID()
	asMember(ws, user)
	r, m := getInstance(t)
	folder, page := types.NewIDV7Random(), types.NewIDV7Random()
	in := documents.SharedInput{WorkspaceID: wsID, Workspace: ws}
	in.Session.User = user
	m.documents.On("RequireEnabled", mock.Anything, wsID).Return(nil).Once()
	m.documents.On("Shared", mock.Anything, docsModule.SharedParams{
		Workspace: wsID, Viewer: docsModule.Viewer{User: user}, Limit: in.Limit(), Offset: in.Offset(),
	}).Return(docsModule.SharedItems{
		Folders:   []docsModule.Folder{{ID: folder, Name: "Board"}},
		Documents: []docsModule.Document{{ID: page, Name: "Notes", Profile: docsModule.ProfilePage}},
		Total:     1,
		Levels:    map[types.IDV7]docsModule.Level{folder: docsModule.LevelEdit, page: docsModule.LevelView},
	}, nil).Once()

	resp, err := r.HandleGetShared(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(documents.SharedOutput)
	require.True(t, ok)
	require.Len(t, out.Folders, 1)
	assert.Equal(t, "edit", out.Folders[0].Access)
	require.Len(t, out.Documents, 1)
	assert.Equal(t, "view", out.Documents[0].Access)
}

func Test_Resource_Backlinks(t *testing.T) {
	user, page := types.NewIDV7Random(), types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	wsID := ws.ID()
	asMember(ws, user)
	r, m := getInstance(t)
	seen, hidden := types.NewIDV7Random(), types.NewIDV7Random()
	expectPage(m, wsID, page)
	expectDocumentLevel(m, wsID, page, docsModule.LevelView)
	in := documents.BacklinksInput{DocumentID: page, WorkspaceID: wsID, Workspace: ws}
	in.Session.User = user
	m.documents.On("ReferencingDocuments", mock.Anything, docsModule.ReferencingParams{
		Workspace: wsID, Kind: docsModule.ReferencePage, Target: page, Limit: documents.MaxBacklinks,
	}).Return([]docsModule.Document{
		{ID: seen, Workspace: wsID, Name: "Plan", Profile: docsModule.ProfilePage},
		{ID: hidden, Workspace: wsID, Name: "Secret", Profile: docsModule.ProfilePage},
	}, int64(2), nil).Once()
	m.documents.On("DocumentLevels", mock.Anything, wsID, docsModule.Viewer{User: user},
		mock.MatchedBy(func(d []docsModule.Document) bool { return len(d) == 2 })).
		Return(map[types.IDV7]docsModule.Level{seen: docsModule.LevelEdit}, nil).Once()

	resp, err := r.HandleGetBacklinks(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(documents.ListOutput)
	require.True(t, ok)
	require.Len(t, out.List, 1)
	assert.Equal(t, seen, out.List[0].ID)
	assert.Equal(t, "edit", out.List[0].Access)
}
