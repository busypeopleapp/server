package documents_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

var aclColumns = []string{
	"id", "workspace", "document", "folder", "principal", "principal_user", "principal_group",
	"principal_project", "principal_chat", "level", "source", "created_by", "created_at",
}

// aclRow is an access entry on a page (document) or a folder.
type aclRow struct {
	document, folder types.NullIDV7
	principal        repository.DocumentsPrincipal
	id               types.NullIDV7
	level            repository.DocumentsAccessLevel
}

func (r aclRow) values(ws types.IDV7) []any {
	var user, group, project, chat types.NullIDV7
	switch r.principal {
	case repository.DocumentsPrincipalUser:
		user = r.id
	case repository.DocumentsPrincipalGroup:
		group = r.id
	case repository.DocumentsPrincipalProjectMembers, repository.DocumentsPrincipalProjectAdmins:
		project = r.id
	case repository.DocumentsPrincipalChatParticipants:
		chat = r.id
	case repository.DocumentsPrincipalWorkspaceMembers, repository.DocumentsPrincipalWorkspaceAdmins:
	}
	return []any{
		types.NewIDV7Random(), ws, r.document, r.folder, r.principal, user, group, project, chat, r.level,
		repository.DocumentsAclSourceDirect, types.NullIDV7{}, time.Now(),
	}
}

// accessFolder is a folder as the access resolution reads it.
type accessFolder struct {
	id         types.IDV7
	parent     types.NullIDV7
	restricted bool
	system     string
}

// viewerState is what the resolution loads about a viewer and the
// workspace.
type viewerState struct {
	groups   []types.IDV7
	projects map[types.IDV7]bool
	folders  []accessFolder
	entries  []aclRow // entries are on folders.
}

// expectLoad stages what the access resolution loads.
func expectLoad(q pgxmock.PgxConnIface, ws, viewer types.IDV7, s viewerState) {
	groups := pgxmock.NewRows([]string{"group"})
	for _, g := range s.groups {
		groups.AddRow(g)
	}
	q.ExpectQuery("-- name: SelectViewerGroups").WithArgs(ws, viewer).WillReturnRows(groups)
	projects := pgxmock.NewRows([]string{"project", "is_admin"})
	for p, admin := range s.projects {
		projects.AddRow(p, admin)
	}
	q.ExpectQuery("-- name: SelectViewerProjects").WithArgs(ws, viewer).WillReturnRows(projects)
	q.ExpectQuery("-- name: SelectViewerChats").WithArgs(ws, viewer).
		WillReturnRows(pgxmock.NewRows([]string{"chat"}))
	folders := pgxmock.NewRows([]string{"id", "parent", "restricted", "system", "project"})
	for _, f := range s.folders {
		system := repository.NullDocumentsFolderSystem{}
		if f.system != "" {
			system = repository.NullDocumentsFolderSystem{
				DocumentsFolderSystem: repository.DocumentsFolderSystem(f.system), Valid: true,
			}
		}
		folders.AddRow(f.id, f.parent, f.restricted, system, types.NullIDV7{})
	}
	q.ExpectQuery("-- name: SelectWorkspaceFoldersAccess").WithArgs(ws).WillReturnRows(folders)
	entries := pgxmock.NewRows(aclColumns)
	for _, e := range s.entries {
		entries.AddRow(e.values(ws)...)
	}
	q.ExpectQuery("-- name: SelectWorkspaceFolderAccessEntries").WithArgs(ws).WillReturnRows(entries)
}

func Test_Instance_FolderLevels(t *testing.T) {
	ws, viewer := types.NewIDV7Random(), types.NewIDV7Random()
	root, child, private, projects := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	project, projectFolder, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	nullID := func(id types.IDV7) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&id) }
	state := viewerState{
		groups:   []types.IDV7{group},
		projects: map[types.IDV7]bool{project: false},
		folders: []accessFolder{
			{id: root},
			{id: child, parent: nullID(root)},
			{id: private, parent: nullID(root), restricted: true},
			{id: projects, restricted: true, system: "projects"},
			{id: projectFolder, parent: nullID(projects), restricted: true, system: "project"},
		},
		entries: []aclRow{
			{folder: nullID(root), principal: repository.DocumentsPrincipalWorkspaceMembers,
				level: repository.DocumentsAccessLevelView},
			{folder: nullID(child), principal: repository.DocumentsPrincipalGroup, id: nullID(group),
				level: repository.DocumentsAccessLevelEdit},
			{folder: nullID(projectFolder), principal: repository.DocumentsPrincipalProjectMembers,
				id: nullID(project), level: repository.DocumentsAccessLevelEdit},
			{folder: nullID(projectFolder), principal: repository.DocumentsPrincipalProjectAdmins,
				id: nullID(project), level: repository.DocumentsAccessLevelManage},
		},
	}

	t.Run("inherits, unless restricted", func(t *testing.T) {
		i, m := getInstance(t)
		expectLoad(m.read, ws, viewer, state)

		levels, err := i.FolderLevels(t.Context(), ws, documents.Viewer{User: viewer},
			[]types.IDV7{root, child, private, projects, projectFolder, types.NewIDV7Random()})
		require.NoError(t, err)
		assert.Equal(t, documents.LevelView, levels[root])
		// Its group edits it; the workspace members view it, from its parent.
		assert.Equal(t, documents.LevelEdit, levels[child])
		assert.Equal(t, documents.LevelNone, levels[private])
		// A member of a project views /projects, and edits its project's folder.
		assert.Equal(t, documents.LevelView, levels[projects])
		assert.Equal(t, documents.LevelEdit, levels[projectFolder])
		assert.Len(t, levels, 6)
	})

	t.Run("/projects is hidden from those in no project", func(t *testing.T) {
		i, m := getInstance(t)
		s := state
		s.projects = nil
		expectLoad(m.read, ws, viewer, s)

		levels, err := i.FolderLevels(t.Context(), ws, documents.Viewer{User: viewer}, []types.IDV7{projects})
		require.NoError(t, err)
		assert.Equal(t, documents.LevelNone, levels[projects])
	})

	t.Run("workspace admins manage everything without loading", func(t *testing.T) {
		i, _ := getInstance(t)
		levels, err := i.FolderLevels(t.Context(), ws, documents.Viewer{User: viewer, Admin: true},
			[]types.IDV7{private})
		require.NoError(t, err)
		assert.Equal(t, documents.LevelManage, levels[private])
	})
}

func Test_Instance_DocumentLevels(t *testing.T) {
	ws, viewer := types.NewIDV7Random(), types.NewIDV7Random()
	folder := types.NewIDV7Random()
	nullID := func(id types.IDV7) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&id) }
	state := viewerState{
		folders: []accessFolder{{id: folder}},
		entries: []aclRow{{folder: nullID(folder), principal: repository.DocumentsPrincipalWorkspaceMembers,
			level: repository.DocumentsAccessLevelView}},
	}

	t.Run("owners manage; pages inherit unless restricted", func(t *testing.T) {
		i, m := getInstance(t)
		owned, inherited, restricted, shared := types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random(), types.NewIDV7Random()
		expectLoad(m.read, ws, viewer, state)
		m.read.ExpectQuery("-- name: SelectOwnedDocuments").
			WithArgs(viewer, []types.IDV7{owned, inherited, restricted, shared}).
			WillReturnRows(pgxmock.NewRows([]string{"document"}).AddRow(owned))
		m.read.ExpectQuery("-- name: SelectDocumentsAccessEntries").
			WithArgs([]types.IDV7{owned, inherited, restricted, shared}).
			WillReturnRows(pgxmock.NewRows(aclColumns).AddRow(aclRow{
				document: nullID(shared), principal: repository.DocumentsPrincipalUser, id: nullID(viewer),
				level: repository.DocumentsAccessLevelComment,
			}.values(ws)...))

		page := func(id types.IDV7, restricted bool) documents.Document {
			return documents.Document{ID: id, Workspace: ws, Profile: documents.ProfilePage,
				Folder: nullID(folder), Restricted: restricted}
		}
		levels, err := i.DocumentLevels(t.Context(), ws, documents.Viewer{User: viewer}, []documents.Document{
			page(owned, true), page(inherited, false), page(restricted, true), page(shared, true),
		})
		require.NoError(t, err)
		assert.Equal(t, documents.LevelManage, levels[owned])
		assert.Equal(t, documents.LevelView, levels[inherited])
		assert.Equal(t, documents.LevelNone, levels[restricted])
		assert.Equal(t, documents.LevelComment, levels[shared])
	})

	t.Run("descriptions follow their project", func(t *testing.T) {
		i, m := getInstance(t)
		member, public, private := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		s := state
		s.projects = map[types.IDV7]bool{member: false}
		expectLoad(m.read, ws, viewer, s)
		for project, isPrivate := range map[types.IDV7]bool{public: false, private: true} {
			p := projectsMocks.NewProject(t)
			p.On("Private").Return(isPrivate).Once()
			m.projects.On("Get", mock.Anything, project).Return(p, nil).Once()
		}

		description := func(project types.IDV7) documents.Document {
			return documents.Document{ID: types.NewIDV7Random(), Workspace: ws,
				Profile: documents.ProfileTaskDescription, Project: nullID(project)}
		}
		docs := []documents.Document{description(member), description(public), description(private)}
		levels, err := i.DocumentLevels(t.Context(), ws, documents.Viewer{User: viewer}, docs)
		require.NoError(t, err)
		assert.Equal(t, documents.LevelEdit, levels[docs[0].ID])
		assert.Equal(t, documents.LevelView, levels[docs[1].ID])
		assert.Equal(t, documents.LevelNone, levels[docs[2].ID])
	})
}

func Test_Instance_SetFolderAccess(t *testing.T) {
	ws, actor, folder := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an entry without its principal's id is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		err := i.SetFolderAccess(t.Context(), ws, folder, false,
			[]documents.NewEntry{{Principal: documents.PrincipalGroup, Level: documents.LevelView}}, &actor)
		require.ErrorIs(t, err, documents.ErrInvalidEntry)
	})

	t.Run("a principal given twice is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		entry := documents.NewEntry{Principal: documents.PrincipalWorkspaceMembers, Level: documents.LevelView}
		err := i.SetFolderAccess(t.Context(), ws, folder, false, []documents.NewEntry{entry, entry}, &actor)
		require.ErrorIs(t, err, documents.ErrInvalidEntry)
	})

	t.Run("a group of another workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		group := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectWorkspaceGroupsAmong").WithArgs(ws, []types.IDV7{group}).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		err := i.SetFolderAccess(t.Context(), ws, folder, false, []documents.NewEntry{{
			Principal: documents.PrincipalGroup, ID: types.NewNullIDV7FromIDV7(&group), Level: documents.LevelEdit,
		}}, &actor)
		require.ErrorIs(t, err, documents.ErrInvalidPrincipal)
	})

	t.Run("a project's folder stays restricted", func(t *testing.T) {
		i, m := getInstance(t)
		project := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectAncestors(m.write, folder, ws, ancestor{project: project})
		expectFolder(m.write, folder, ws, folderRow{system: "project", project: project})
		m.write.ExpectRollback()

		err := i.SetFolderAccess(t.Context(), ws, folder, false, nil, &actor)
		require.ErrorIs(t, err, documents.ErrSystemFolder)
	})

	t.Run("replaces the direct entries", func(t *testing.T) {
		i, m := getInstance(t)
		folderID := types.NewNullIDV7FromIDV7(&folder)
		m.write.ExpectBegin()
		expectAncestors(m.write, folder, ws, ancestor{})
		expectFolder(m.write, folder, ws, folderRow{})
		m.write.ExpectExec("-- name: DeleteDirectAccessEntries").WithArgs(types.NullIDV7{}, folderID).
			WillReturnResult(pgxmock.NewResult("DELETE", 2))
		expectEntry(m.write, ws, types.NullIDV7{}, folderID, repository.DocumentsPrincipalWorkspaceMembers,
			types.NullIDV7{}, types.NullIDV7{}, repository.DocumentsAccessLevelComment,
			repository.DocumentsAclSourceDirect, types.NewNullIDV7FromIDV7(&actor))
		m.write.ExpectExec("-- name: SetFolderRestricted").WithArgs(folder, true).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectLive(m, documents.EventAccessChanged)
		m.write.ExpectCommit()

		require.NoError(t, i.SetFolderAccess(t.Context(), ws, folder, true, []documents.NewEntry{
			{Principal: documents.PrincipalWorkspaceMembers, Level: documents.LevelComment},
		}, &actor))
	})
}

func Test_Instance_Shared(t *testing.T) {
	ws, viewer := types.NewIDV7Random(), types.NewIDV7Random()
	hiddenRoot, sharedFolder, visibleRoot := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	nullID := func(id types.IDV7) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&id) }

	t.Run("folders and pages seen while their parent is not", func(t *testing.T) {
		i, m := getInstance(t)
		expectLoad(m.read, ws, viewer, viewerState{
			folders: []accessFolder{
				{id: hiddenRoot},
				{id: sharedFolder, parent: nullID(hiddenRoot)},
				{id: visibleRoot},
			},
			entries: []aclRow{
				{folder: nullID(sharedFolder), principal: repository.DocumentsPrincipalUser, id: nullID(viewer),
					level: repository.DocumentsAccessLevelEdit},
				{folder: nullID(visibleRoot), principal: repository.DocumentsPrincipalWorkspaceMembers,
					level: repository.DocumentsAccessLevelView},
			},
		})
		expectFolder(m.read, sharedFolder, ws, folderRow{})
		page := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectSharedDocuments").
			WithArgs(ws, int32(20), int32(0), []types.IDV7{hiddenRoot}, viewer,
				[]types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil)).
			WillReturnRows(pgxmock.NewRows(documentListColumns).AddRow(append(docRow{
				ID: page, Workspace: ws, Folder: nullID(hiddenRoot), Name: "Notes",
			}.values(), int64(1))...))
		m.read.ExpectQuery("-- name: SelectOwnedDocuments").WithArgs(viewer, []types.IDV7{page}).
			WillReturnRows(pgxmock.NewRows([]string{"document"}).AddRow(page))
		m.read.ExpectQuery("-- name: SelectDocumentsAccessEntries").WithArgs([]types.IDV7{page}).
			WillReturnRows(pgxmock.NewRows(aclColumns))

		items, err := i.Shared(t.Context(), documents.SharedParams{
			Workspace: ws, Viewer: documents.Viewer{User: viewer}, Limit: 20,
		})
		require.NoError(t, err)
		require.Len(t, items.Folders, 1)
		assert.Equal(t, sharedFolder, items.Folders[0].ID)
		assert.Equal(t, documents.LevelEdit, items.Levels[sharedFolder])
		require.Len(t, items.Documents, 1)
		assert.Equal(t, documents.LevelManage, items.Levels[page])
		assert.Equal(t, int64(1), items.Total)
	})

	t.Run("nothing for a workspace admin", func(t *testing.T) {
		i, _ := getInstance(t)
		items, err := i.Shared(t.Context(), documents.SharedParams{
			Workspace: ws, Viewer: documents.Viewer{User: viewer, Admin: true}, Limit: 20,
		})
		require.NoError(t, err)
		assert.Empty(t, items.Folders)
		assert.Empty(t, items.Documents)
	})
}
