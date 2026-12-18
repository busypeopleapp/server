package documents_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Instance_Links(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()
	page := func(m mocks, folder types.NullIDV7) {
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: ws, Folder: folder, Name: "Spec"}.rows())
	}

	t.Run("a page is not linked into its own home", func(t *testing.T) {
		i, m := getInstance(t)
		home := types.NewIDV7Random()
		homeID := types.NewNullIDV7FromIDV7(&home)
		m.write.ExpectBegin()
		page(m, homeID)
		expectAncestors(m.write, home, ws)
		m.write.ExpectRollback()

		require.ErrorIs(t, i.LinkFolder(t.Context(), ws, id, home, nil), documents.ErrHomeFolder)
	})

	t.Run("linking a page into a folder tells the folder's level", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()
		m.write.ExpectBegin()
		page(m, types.NullIDV7{})
		expectAncestors(m.write, folder, ws)
		expectSiblings(m.write, ws, types.NewNullIDV7FromIDV7(&folder), "V")
		m.write.ExpectExec("-- name: InsertFolderLink").WithArgs(id, folder, "k", types.NullIDV7{}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectLiveData(m, documents.EventLinkAdded, func(e documents.LiveEvent) bool {
			return *e.Document == id && len(e.Folders) == 1 && e.Folders[0] == folder && !e.Root
		})
		m.write.ExpectCommit()

		require.NoError(t, i.LinkFolder(t.Context(), ws, id, folder, nil))
	})

	t.Run("a page of another workspace is unknown", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: types.NewIDV7Random(), Name: "Spec"}.rows())
		m.write.ExpectRollback()

		require.ErrorIs(t, i.LinkFolder(t.Context(), ws, id, types.NewIDV7Random(), nil), documents.ErrNoSuchDocument)
	})

	t.Run("an archived project cannot be linked", func(t *testing.T) {
		i, m := getInstance(t)
		project := types.NewIDV7Random()
		p := projectsMocks.NewProject(t)
		p.On("Workspace").Return(ws).Maybe()
		p.On("ArchivedAt").Return(new(time.Now())).Maybe()
		m.write.ExpectBegin()
		page(m, types.NullIDV7{})
		m.projects.On("Get", mock.Anything, project, mock.Anything).Return(p, nil).Once()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.LinkProject(t.Context(), ws, id, project, nil), projectsPkg.ErrProjectArchived)
	})

	t.Run("a page keeps its last owner", func(t *testing.T) {
		i, m := getInstance(t)
		owner := types.NewIDV7Random()
		m.write.ExpectBegin()
		page(m, types.NullIDV7{})
		m.write.ExpectQuery("-- name: SelectDocumentOwners").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(owner))
		m.write.ExpectExec("-- name: DeleteDocumentOwner").WithArgs(id, owner).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectRollback()

		require.ErrorIs(t, i.RemoveOwner(t.Context(), ws, id, owner), documents.ErrLastOwner)
	})

	t.Run("moving next to a page of another folder is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		page(m, types.NullIDV7{})
		expectSiblings(m.write, ws, types.NullIDV7{}, "V")
		m.write.ExpectRollback()

		stranger := types.NewIDV7Random()
		_, err := i.Move(t.Context(), ws, id, types.NullIDV7{}, documents.Position{After: &stranger}, nil)
		require.ErrorIs(t, err, documents.ErrInvalidPosition)
	})

	t.Run("trashing a page", func(t *testing.T) {
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		m.write.ExpectBegin()
		page(m, types.NullIDV7{})
		m.write.ExpectQuery("-- name: SetDocumentTrashed").
			WithArgs(id, true, types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}).
			WillReturnRows(docRow{ID: id, Workspace: ws, Name: "Spec", Trashed: true}.rows())
		m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"project"}))
		expectPublish(m, messages.TypeDocumentUpdated)
		expectLive(m, documents.EventDocumentTrashed)
		m.write.ExpectCommit()

		require.NoError(t, i.Trash(t.Context(), ws, id, &actor))
	})
}

func Test_Instance_ProjectFolders(t *testing.T) {
	ws, project := types.NewIDV7Random(), types.NewIDV7Random()
	mockProject := func(t *testing.T, m mocks, name string) {
		p := projectsMocks.NewProject(t)
		p.On("ID").Return(project).Maybe()
		p.On("Workspace").Return(ws).Maybe()
		p.On("Name").Return(name).Maybe()
		m.projects.On("Get", mock.Anything, project, mock.Anything).Return(p, nil).Once()
	}

	t.Run("a new project gets its folder in /projects", func(t *testing.T) {
		i, m := getInstance(t)
		root := types.NewIDV7Random()
		mockProject(t, m, "Apollo")
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectFolder").WithArgs(project).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectProjectsFolder").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows(folderColumns).AddRow(folderRow{system: "projects"}.values(root, ws)...))
		expectSiblings(m.write, ws, types.NewNullIDV7FromIDV7(&root))
		folder := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertFolder").
			WithArgs(ws, "Apollo", "V", true, types.NewNullIDV7FromIDV7(&root), pgxmock.AnyArg(),
				types.NewNullIDV7FromIDV7(&project), types.NullIDV7{}).
			WillReturnRows(pgxmock.NewRows(folderColumns).
				AddRow(folderRow{system: "project", project: project}.values(folder, ws)...))
		// Its members edit it, its admins manage it.
		folderID, projectID := types.NewNullIDV7FromIDV7(&folder), types.NewNullIDV7FromIDV7(&project)
		expectEntry(
			m.write,
			ws,
			types.NullIDV7{},
			folderID,
			repository.DocumentsPrincipalProjectMembers,
			projectID,
			types.NullIDV7{},
			repository.DocumentsAccessLevelEdit,
			repository.DocumentsAclSourceSystem,
			types.NullIDV7{},
		)
		expectEntry(
			m.write,
			ws,
			types.NullIDV7{},
			folderID,
			repository.DocumentsPrincipalProjectAdmins,
			projectID,
			types.NullIDV7{},
			repository.DocumentsAccessLevelManage,
			repository.DocumentsAclSourceSystem,
			types.NullIDV7{},
		)
		expectLive(m, documents.EventFolderCreated)
		m.write.ExpectCommit()

		require.NoError(t, i.SyncProjectFolder(t.Context(), project))
	})

	t.Run("a renamed project renames its folder", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()
		mockProject(t, m, "Artemis")
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectFolder").WithArgs(project).
			WillReturnRows(pgxmock.NewRows(folderColumns).
				AddRow(folderRow{system: "project", project: project}.values(folder, ws)...))
		m.write.ExpectQuery("-- name: RenameFolder").WithArgs(folder, ws, "Artemis").
			WillReturnRows(pgxmock.NewRows(folderColumns).
				AddRow(folderRow{system: "project", project: project}.values(folder, ws)...))
		expectLive(m, documents.EventFolderRenamed)
		m.write.ExpectCommit()

		require.NoError(t, i.SyncProjectFolder(t.Context(), project))
	})

	t.Run("a deleted project trashes the pages of its folder", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectFolder").WithArgs(project).
			WillReturnRows(pgxmock.NewRows(folderColumns).
				AddRow(folderRow{system: "project", project: project}.values(folder, ws)...))
		m.write.ExpectExec("-- name: TrashProjectFolderDocuments").WithArgs(project).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		m.write.ExpectExec("-- name: DeleteFolder").WithArgs(folder).WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectLive(m, documents.EventFolderDeleted)
		m.write.ExpectCommit()

		require.NoError(t, i.DropProjectFolder(t.Context(), project))
	})

	t.Run("an unknown project is skipped", func(t *testing.T) {
		i, m := getInstance(t)
		m.projects.On("Get", mock.Anything, project, mock.Anything).
			Return(nil, fmt.Errorf("gone: %w", projectsPkg.ErrNoSuchProject)).Once()

		require.NoError(t, i.SyncProjectFolder(t.Context(), project))
	})
}
