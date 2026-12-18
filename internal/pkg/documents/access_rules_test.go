package documents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_RequireLevel(t *testing.T) {
	for _, c := range []struct {
		name          string
		level, min    documents.Level
		want          error
		wantForbidden bool
	}{
		{name: "enough", level: documents.LevelEdit, min: documents.LevelEdit},
		{name: "more than enough", level: documents.LevelManage, min: documents.LevelView},
		{name: "hidden", level: documents.LevelNone, min: documents.LevelView, want: documents.ErrNoSuchDocument},
		{name: "seen, not enough", level: documents.LevelComment, min: documents.LevelEdit, wantForbidden: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := documents.RequireLevel(c.level, c.min, documents.ErrNoSuchDocument)
			switch {
			case c.wantForbidden:
				require.ErrorIs(t, err, documents.ErrForbidden)
			case c.want != nil:
				require.ErrorIs(t, err, c.want)
			default:
				require.NoError(t, err)
			}
		})
	}
}

func Test_RequireInWorkspace(t *testing.T) {
	ws := types.NewIDV7Random()
	project := types.NewIDV7Random()

	page := documents.Document{Workspace: ws, Profile: documents.ProfilePage}
	require.NoError(t, documents.RequireInWorkspace(page, ws))
	require.ErrorIs(t, documents.RequireInWorkspace(page, types.NewIDV7Random()), documents.ErrNoSuchDocument)

	description := documents.Document{Workspace: ws, Profile: documents.ProfileTaskDescription}
	require.ErrorIs(t, documents.RequireInWorkspace(description, ws), documents.ErrNoSuchDocument, "no project")
	description.Project = types.NewNullIDV7FromIDV7(&project)
	require.NoError(t, documents.RequireInWorkspace(description, ws))

	assert.False(t, documents.NeedsOpenProject(page, documents.LevelManage))
	assert.False(t, documents.NeedsOpenProject(description, documents.LevelComment))
	assert.True(t, documents.NeedsOpenProject(description, documents.LevelEdit))
}

func Test_Instance_AccessDocument(t *testing.T) {
	ws := types.NewIDV7Random()
	id := types.NewIDV7Random()
	project := types.NewIDV7Random()
	// A workspace admin manages everything, without loading the entries.
	admin := documents.Viewer{User: types.NewIDV7Random(), Admin: true}
	description := docRow{
		ID: id, Workspace: ws, Profile: repository.DocumentProfileTaskDescription,
		Project: types.NewNullIDV7FromIDV7(&project),
	}

	t.Run("a page, with the documents base", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").
			WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: ws}.rows())
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(true, nil).Once()

		d, level, err := i.AccessDocument(t.Context(), ws, admin, id, documents.LevelManage)
		require.NoError(t, err)
		assert.Equal(t, id, d.ID)
		assert.Equal(t, documents.LevelManage, level)
	})

	t.Run("in a transaction, on the primary", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		m.write.ExpectQuery("-- name: SelectDocumentByID").
			WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: ws}.rows())
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(true, nil).Once()

		d, level, err := i.AccessDocumentInTx(t.Context(), tx, ws, admin, id, documents.LevelView)
		require.NoError(t, err)
		assert.Equal(t, id, d.ID)
		assert.Equal(t, documents.LevelManage, level)
	})

	t.Run("a page without the documents base", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").
			WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: ws}.rows())
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(false, nil).Once()

		_, _, err := i.AccessDocument(t.Context(), ws, admin, id, documents.LevelView)
		require.ErrorIs(t, err, documents.ErrDisabled)
	})

	t.Run("a page of another workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: types.NewIDV7Random()}.rows())

		_, _, err := i.AccessDocument(t.Context(), ws, admin, id, documents.LevelView)
		require.ErrorIs(t, err, documents.ErrNoSuchDocument)
	})

	t.Run("a description is commented on whatever its project", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).WillReturnRows(description.rows())

		_, level, err := i.AccessDocument(t.Context(), ws, admin, id, documents.LevelComment)
		require.NoError(t, err)
		assert.Equal(t, documents.LevelManage, level)
	})

	t.Run("a description of an archived project cannot change", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).WillReturnRows(description.rows())
		p := projectsMocks.NewProject(t)
		p.On("ArchivedAt").Return(new(time.Now())).Once()
		m.projects.On("Get", mock.Anything, project).Return(p, nil).Once()

		_, _, err := i.AccessDocument(t.Context(), ws, admin, id, documents.LevelEdit)
		require.ErrorIs(t, err, projects.ErrProjectArchived)
	})

	t.Run("a description of a missing project is missing", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).WillReturnRows(description.rows())
		m.projects.On("Get", mock.Anything, project).Return(nil, projects.ErrNoSuchProject).Once()

		_, _, err := i.AccessDocument(t.Context(), ws, admin, id, documents.LevelEdit)
		require.ErrorIs(t, err, documents.ErrNoSuchDocument)
	})
}

func Test_Instance_AccessFolder(t *testing.T) {
	ws := types.NewIDV7Random()
	viewer := documents.Viewer{User: types.NewIDV7Random()}

	t.Run("the root takes pages from everyone", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(true, nil).Once()

		level, err := i.AccessFolder(t.Context(), ws, viewer, types.NullIDV7{}, documents.LevelEdit)
		require.NoError(t, err)
		assert.Equal(t, documents.LevelEdit, level)
	})

	t.Run("the root is not managed", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(true, nil).Once()

		_, err := i.AccessFolder(t.Context(), ws, viewer, types.NullIDV7{}, documents.LevelManage)
		require.ErrorIs(t, err, documents.ErrForbidden)
	})

	t.Run("without the documents base", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(false, nil).Once()

		_, err := i.AccessFolder(t.Context(), ws, viewer, types.NullIDV7{}, documents.LevelView)
		require.ErrorIs(t, err, documents.ErrDisabled)
	})

	t.Run("a workspace admin manages a folder", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()
		m.wsSettings.On("Bool", mock.Anything, ws, documents.WorkspaceEnabled).Return(true, nil).Once()

		level, err := i.AccessFolder(t.Context(), ws, documents.Viewer{User: viewer.User, Admin: true},
			types.NewNullIDV7FromIDV7(&folder), documents.LevelManage)
		require.NoError(t, err)
		assert.Equal(t, documents.LevelManage, level)
	})
}
