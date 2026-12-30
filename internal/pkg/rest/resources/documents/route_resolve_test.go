package documents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/groups"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Resource_Resolve(t *testing.T) {
	user := types.NewIDV7Random()

	t.Run("documents and folders follow their access", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		seen, hidden, gone, foreign := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		folder, missing := types.NewIDV7Random(), types.NewIDV7Random()
		for _, id := range []types.IDV7{seen, hidden} {
			m.documents.On("Get", mock.Anything, id).Return(docsModule.Document{
				ID: id, Workspace: wsID, Profile: docsModule.ProfilePage, Name: "Spec",
			}, nil).Once()
		}
		m.documents.On("Get", mock.Anything, gone).Return(docsModule.Document{}, docsModule.ErrNoSuchDocument).Once()
		m.documents.On("Get", mock.Anything, foreign).
			Return(docsModule.Document{ID: foreign, Workspace: types.NewIDV7Random()}, nil).Once()
		m.documents.On("DocumentLevels", mock.Anything, wsID, docsModule.Viewer{User: user}, mock.Anything).
			Return(map[types.IDV7]docsModule.Level{seen: docsModule.LevelEdit}, nil).Once()
		m.documents.On("GetFolder", mock.Anything, wsID, folder).
			Return(docsModule.Folder{ID: folder, Name: "Specs"}, nil).Once()
		m.documents.On("GetFolder", mock.Anything, wsID, missing).
			Return(docsModule.Folder{}, docsModule.ErrNoSuchFolder).Once()
		m.documents.On("FolderLevels", mock.Anything, wsID, docsModule.Viewer{User: user}, []types.IDV7{folder}).
			Return(map[types.IDV7]docsModule.Level{folder: docsModule.LevelView}, nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{Kind: "document", ID: seen}, {Kind: "document", ID: hidden}, {Kind: "document", ID: gone},
			{Kind: "document", ID: foreign}, {Kind: "document", ID: seen},
			{Kind: "folder", ID: folder}, {Kind: "folder", ID: missing},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		assert.Equal(t, documents.ResolvedDocument{Name: "Spec", Profile: "page", Access: "edit"},
			out.Documents[seen.String()])
		assert.Equal(t, documents.ResolvedDocument{Restricted: true}, out.Documents[hidden.String()])
		assert.True(t, out.Documents[gone.String()].Deleted)
		assert.True(t, out.Documents[foreign.String()].Deleted)
		assert.Equal(t, "Specs", out.Folders[folder.String()].Name)
		assert.True(t, out.Folders[missing.String()].Deleted)
		assert.Empty(t, out.Tasks)
	})

	t.Run("comments come with where they are, read at once", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		onPage, onTask, hidden, page := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random()
		for id, profile := range map[types.IDV7]docsModule.Profile{
			onPage: docsModule.ProfileComment, onTask: docsModule.ProfileComment,
			hidden: docsModule.ProfileComment, page: docsModule.ProfilePage,
		} {
			m.documents.On("Get", mock.Anything, id).
				Return(docsModule.Document{ID: id, Workspace: wsID, Profile: profile}, nil).Once()
		}
		m.documents.On("DocumentLevels", mock.Anything, wsID, docsModule.Viewer{User: user}, mock.Anything).
			Return(map[types.IDV7]docsModule.Level{
				onPage: docsModule.LevelComment, onTask: docsModule.LevelView, page: docsModule.LevelView,
			}, nil).Once()
		pageThread, taskThread, task := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		// Only the comments the caller sees are asked for.
		m.documents.On("CommentTargets", mock.Anything, []types.IDV7{onPage, onTask}).
			Return(map[types.IDV7]docsModule.CommentTarget{
				onPage: {Thread: pageThread, Document: types.NewNullIDV7FromIDV7(&page)},
				onTask: {Thread: taskThread, Task: types.NewNullIDV7FromIDV7(&task)},
			}, nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{Kind: "document", ID: onPage}, {Kind: "document", ID: hidden}, {Kind: "document", ID: onTask},
			{Kind: "document", ID: page},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		for id, want := range map[types.IDV7]string{
			onPage: `{"profile":"comment","access":"comment","comment":{"thread":"` + pageThread.String() +
				`","document":"` + page.String() + `"}}`,
			onTask: `{"profile":"comment","access":"view","comment":{"thread":"` + taskThread.String() +
				`","task":"` + task.String() + `"}}`,
			hidden: `{"restricted":true}`,
			page:   `{"profile":"page","access":"view"}`,
		} {
			got, errJSON := json.Marshal(out.Documents[id.String()])
			require.NoError(t, errJSON)
			assert.JSONEq(t, want, string(got))
		}
	})

	t.Run("tasks and projects follow the project's visibility", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		asMember(ws, user)
		r, m := getInstance(t)
		open, private, mine := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		task, hiddenTask := types.NewIDV7Random(), types.NewIDV7Random()
		project := func(id types.IDV7, name string, isPrivate bool) *projectsMocks.Project {
			p := projectsMocks.NewProject(t)
			p.On("ID").Return(id).Maybe()
			p.On("Workspace").Return(wsID).Maybe()
			p.On("Name").Return(name).Maybe()
			p.On("Slug").Return("").Maybe()
			p.On("LucideIcon").Return("").Maybe()
			p.On("Private").Return(isPrivate).Maybe()
			p.On("ArchivedAt").Return(nil).Maybe()
			return p
		}
		m.projects.On("Get", mock.Anything, open).Return(project(open, "Apollo", false), nil)
		m.projects.On("Get", mock.Anything, private).Return(project(private, "Secret", true), nil)
		m.projects.On("Get", mock.Anything, mine).Return(project(mine, "Mine", true), nil)
		m.projects.On("GetUserProjectsInWorkspace", mock.Anything, user, wsID).
			Return([]projectsPkg.Project{project(mine, "Mine", true)}, nil).Once()
		m.projects.On("GetTask", mock.Anything, task).
			Return(projectsPkg.Task{ID: task, Number: 12, Name: "Ship", Project: open}, nil).Once()
		m.projects.On("GetTask", mock.Anything, hiddenTask).
			Return(projectsPkg.Task{ID: hiddenTask, Name: "Plot", Project: private}, nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{Kind: "project", ID: open}, {Kind: "project", ID: private}, {Kind: "project", ID: mine},
			{Kind: "task", ID: task}, {Kind: "task", ID: hiddenTask},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		assert.Equal(t, "Apollo", out.Projects[open.String()].Name)
		assert.Equal(t, documents.ResolvedProject{Restricted: true}, out.Projects[private.String()])
		assert.Equal(t, "Mine", out.Projects[mine.String()].Name)
		assert.Equal(t, int64(12), out.Tasks[task.String()].Number)
		assert.Equal(t, documents.ResolvedTask{Restricted: true}, out.Tasks[hiddenTask.String()])
	})

	t.Run("members and groups", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		wsID := ws.ID()
		r, m := getInstance(t)
		alice, bob, stranger := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		group, oldGroup := types.NewIDV7Random(), types.NewIDV7Random()
		m.members.On("GetMembers", mock.Anything, wsID, []types.IDV7{alice, bob, stranger}).
			Return([]wsPkg.WorkspaceMember{
				{UserID: alice, FirstName: "Alice", Active: true},
				{UserID: bob, FirstName: "Bob", Removed: true},
			}, nil).Once()
		m.groups.On("List", mock.Anything, groups.ListParams{
			Workspace: wsID, IDs: []types.IDV7{group, oldGroup}, Limit: 2,
		}).Return([]groups.Group{{ID: group, Name: "Design", MembersCount: 3}}, int64(1), nil).Once()

		in := documents.ResolveInput{WorkspaceID: wsID, Workspace: ws, References: []documents.ReferenceInput{
			{Kind: "member", ID: alice}, {Kind: "member", ID: bob}, {Kind: "member", ID: stranger},
			{Kind: "group", ID: group}, {Kind: "group", ID: oldGroup},
		}}
		in.Session.User = user
		resp, err := r.HandleResolve(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(documents.ResolveOutput)
		require.True(t, ok)
		assert.Equal(t, documents.ResolvedMember{FirstName: "Alice", Active: true}, out.Members[alice.String()])
		assert.True(t, out.Members[bob.String()].Removed)
		assert.False(t, out.Members[bob.String()].Active)
		assert.True(t, out.Members[stranger.String()].Deleted)
		assert.Equal(t, int64(3), out.Groups[group.String()].MembersCount)
		assert.True(t, out.Groups[oldGroup.String()].Deleted)
	})
}
