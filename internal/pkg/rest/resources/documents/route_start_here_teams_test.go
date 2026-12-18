package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_StartHereAll(t *testing.T) {
	user, doc := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("only workspace admins list every pinned page", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Once()
		in := documents.StartHereInput{All: true}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		_, err := r.HandleGetStartHere(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an admin sees the trashed pages, flagged", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, user).Return(true, nil).Maybe()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Once()
		m.documents.On("StartHereAll", mock.Anything, ws.ID()).Return([]docsModule.StartHerePage{{
			ID: doc, Name: "Old", Profile: docsModule.ProfilePage, TrashedAt: new(time.Now()),
			Labels: []labels.Label{},
		}}, nil).Once()
		expectDocumentLevel(m, ws.ID(), doc, docsModule.LevelEdit)
		m.documents.On("LabelCategories", mock.Anything, ws.ID()).Return([]labels.Category{}, nil).Once()
		in := documents.StartHereInput{All: true}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandleGetStartHere(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.StartHereOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.True(t, out.List[0].Trashed)
	})
}

func Test_Resource_GroupStartHere(t *testing.T) {
	user, doc, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	setup := func(t *testing.T, admin bool) (*documents.Resources, *mocks, *wsMocks.Workspace) {
		t.Helper()
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, user).Return(admin, nil).Maybe()
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Maybe()
		return r, m, ws
	}
	read := func(ws *wsMocks.Workspace) documents.GroupStartHereInput {
		in := documents.GroupStartHereInput{GroupID: group}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		return in
	}
	pin := func(ws *wsMocks.Workspace) documents.GroupStartHereDocumentInput {
		in := documents.GroupStartHereDocumentInput{GroupID: group, DocumentID: doc}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		return in
	}

	t.Run("a group's members read its pages", func(t *testing.T) {
		r, m, ws := setup(t, false)
		m.groups.On("Get", mock.Anything, ws.ID(), group).Return(groups.Group{ID: group}, nil).Once()
		m.groups.On("UserGroups", mock.Anything, ws.ID(), user).Return([]types.IDV7{group}, nil).Once()
		m.documents.On("TeamStartHere", mock.Anything, ws.ID(), docsModule.GroupStartHere(group),
			docsModule.Viewer{User: user}).Return([]docsModule.StartHerePage{}, nil).Once()
		resp, err := r.HandleGetGroupStartHere(t.Context(), read(ws))
		require.NoError(t, err)
		out, ok := resp.Response.(documents.StartHereOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("others do not, and an unknown group is not found", func(t *testing.T) {
		r, m, ws := setup(t, false)
		m.groups.On("Get", mock.Anything, ws.ID(), group).Return(groups.Group{ID: group}, nil).Once()
		m.groups.On("UserGroups", mock.Anything, ws.ID(), user).Return([]types.IDV7{}, nil).Once()
		_, err := r.HandleGetGroupStartHere(t.Context(), read(ws))
		requireRestError(t, err, resterrors.Forbidden)
		m.groups.On("Get", mock.Anything, ws.ID(), group).Return(groups.Group{}, groups.ErrNoSuchGroup).Once()
		_, err = r.HandleGetGroupStartHere(t.Context(), read(ws))
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("only workspace admins manage the list", func(t *testing.T) {
		r, m, ws := setup(t, false)
		m.groups.On("Get", mock.Anything, ws.ID(), group).Return(groups.Group{ID: group}, nil).Times(2)
		_, err := r.HandlePutGroupStartHere(t.Context(), pin(ws))
		requireRestError(t, err, resterrors.Forbidden)
		in := read(ws)
		in.All = true
		_, err = r.HandleGetGroupStartHere(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)

		r, m, ws = setup(t, true)
		m.groups.On("Get", mock.Anything, ws.ID(), group).Return(groups.Group{ID: group}, nil).Times(3)
		m.documents.On("PinTeamStartHere", mock.Anything, ws.ID(), docsModule.GroupStartHere(group), doc, user).
			Return(docsModule.ErrNotPage).Once()
		_, err = r.HandlePutGroupStartHere(t.Context(), pin(ws))
		requireRestError(t, err, resterrors.InvalidRequest)
		m.documents.On("UnpinTeamStartHere", mock.Anything, docsModule.GroupStartHere(group), doc).Return(nil).Once()
		_, err = r.HandleDeleteGroupStartHere(t.Context(), pin(ws))
		require.NoError(t, err)
		order := documents.GroupStartHereOrderInput{GroupID: group, IDs: []types.IDV7{doc}}
		order.WorkspaceID, order.Workspace, order.Session.User = ws.ID(), ws, user
		m.documents.On("OrderTeamStartHere", mock.Anything, docsModule.GroupStartHere(group), []types.IDV7{doc}).
			Return(docsModule.ErrInvalidStartHereOrder).Once()
		_, err = r.HandlePutGroupStartHereOrder(t.Context(), order)
		requireRestError(t, err, resterrors.InvalidRequest)
	})
}

func Test_Resource_ProjectStartHere(t *testing.T) {
	user, doc, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	setup := func(t *testing.T, infos projects.ProjectMemberInfos, private bool, inWorkspace bool) (
		*documents.Resources, *mocks, *wsMocks.Workspace,
	) {
		t.Helper()
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Maybe()
		p := projectsMocks.NewProject(t)
		owner := ws.ID()
		if !inWorkspace {
			owner = types.NewIDV7Random()
		}
		p.On("Workspace").Return(owner).Maybe()
		p.On("Private").Return(private).Maybe()
		p.On("GetMemberInfos", mock.Anything, user).Return(&infos, nil).Maybe()
		m.projects.On("Get", mock.Anything, id).Return(p, nil).Maybe()
		return r, m, ws
	}
	pin := func(ws *wsMocks.Workspace) documents.ProjectStartHereDocumentInput {
		in := documents.ProjectStartHereDocumentInput{ProjectID: id, DocumentID: doc}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		return in
	}
	read := func(ws *wsMocks.Workspace) documents.ProjectStartHereInput {
		in := documents.ProjectStartHereInput{ProjectID: id}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		return in
	}

	t.Run("a project admin manages the list", func(t *testing.T) {
		r, m, ws := setup(t, projects.ProjectMemberInfos{Member: true, Admin: true}, true, true)
		m.documents.On("PinTeamStartHere", mock.Anything, ws.ID(), docsModule.ProjectStartHere(id), doc, user).
			Return(nil).Once()
		_, err := r.HandlePutProjectStartHere(t.Context(), pin(ws))
		require.NoError(t, err)
	})

	t.Run("a member reads, does not manage", func(t *testing.T) {
		r, m, ws := setup(t, projects.ProjectMemberInfos{Member: true}, false, true)
		_, err := r.HandleDeleteProjectStartHere(t.Context(), pin(ws))
		requireRestError(t, err, resterrors.Forbidden)
		m.documents.On("TeamStartHere", mock.Anything, ws.ID(), docsModule.ProjectStartHere(id),
			docsModule.Viewer{User: user}).Return([]docsModule.StartHerePage{}, nil).Once()
		_, err = r.HandleGetProjectStartHere(t.Context(), read(ws))
		require.NoError(t, err)
	})

	t.Run("a non-member: forbidden on a public project, not found on a private one", func(t *testing.T) {
		r, _, ws := setup(t, projects.ProjectMemberInfos{}, false, true)
		_, err := r.HandleGetProjectStartHere(t.Context(), read(ws))
		requireRestError(t, err, resterrors.Forbidden)
		r, _, ws = setup(t, projects.ProjectMemberInfos{}, true, true)
		_, err = r.HandleGetProjectStartHere(t.Context(), read(ws))
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("another workspace's project is not found", func(t *testing.T) {
		r, _, ws := setup(t, projects.ProjectMemberInfos{Member: true, Admin: true}, false, false)
		_, err := r.HandleGetProjectStartHere(t.Context(), read(ws))
		requireRestError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HomeStartHere(t *testing.T) {
	user, doc, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("documents off: an empty list", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(docsModule.ErrDisabled).Once()
		in := documents.HomeStartHereInput{}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandleGetHomeStartHere(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.HomeStartHereOutput)
		require.True(t, ok)
		assert.NotNil(t, out.List)
		assert.Empty(t, out.List)
	})

	t.Run("each page with the lists it comes from", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		asMember(ws, user)
		r, m := getInstance(t)
		m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil).Once()
		m.documents.On("HomeStartHere", mock.Anything, ws.ID(), docsModule.Viewer{User: user}).
			Return([]docsModule.HomeStartHerePage{{
				ID: doc, Name: "Welcome", Profile: docsModule.ProfilePage,
				Labels: []labels.Label{},
				From: []docsModule.StartHereSource{
					{Kind: docsModule.StartHereFromWorkspace},
					{Kind: docsModule.StartHereFromGroup, ID: group, Name: "Design"},
				},
			}}, nil).Once()
		expectDocumentLevel(m, ws.ID(), doc, docsModule.LevelView)
		m.documents.On("LabelCategories", mock.Anything, ws.ID()).Return([]labels.Category{}, nil).Once()
		in := documents.HomeStartHereInput{}
		in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, user
		resp, err := r.HandleGetHomeStartHere(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.HomeStartHereOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "Welcome", out.List[0].Name)
		assert.Equal(t, []documents.StartHereFromOutput{
			{Kind: "workspace"},
			{Kind: "group", ID: &group, Name: "Design"},
		}, out.List[0].From)
	})
}
