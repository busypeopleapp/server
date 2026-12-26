package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// ancestor is a row of SelectFolderAncestors.
type ancestor struct {
	id       types.IDV7 // id is random when zero (but for the folder itself)
	system   repository.DocumentsFolderSystem
	project  types.IDV7
	archived bool
	trashed  bool
}

// expectAncestors stages a folder's ancestors, the folder first.
func expectAncestors(q pgxmock.PgxConnIface, folder, ws types.IDV7, chain ...ancestor) {
	rows := pgxmock.NewRows([]string{
		"id", "workspace", "parent", "name", "system", "project", "integration", "restricted", "trashed_at", "depth",
		"project_archived_at",
	})
	if len(chain) == 0 {
		chain = []ancestor{{}}
	}
	for depth, a := range chain {
		id := a.id
		switch {
		case depth == 0:
			id = folder
		case id.Zero():
			id = types.NewIDV7Random()
		}
		system := repository.NullDocumentsFolderSystem{}
		if a.system != "" {
			system = repository.NullDocumentsFolderSystem{DocumentsFolderSystem: a.system, Valid: true}
		}
		project := types.NullIDV7{}
		if !a.project.Zero() {
			project = types.NewNullIDV7FromIDV7(&a.project)
		}
		archived, trashed := pgtype.Timestamptz{}, pgtype.Timestamptz{}
		if a.archived {
			archived = db.FromTime(time.Now())
		}
		if a.trashed {
			trashed = db.FromTime(time.Now())
		}
		rows.AddRow(id, ws, types.NullIDV7{}, "F", system, project, types.NullIDV7{}, false, trashed, int32(depth),
			archived)
	}
	q.ExpectQuery("-- name: SelectFolderAncestors").WithArgs(folder).WillReturnRows(rows)
}

// folderRow describes a SelectFolder row.
type folderRow struct {
	system  repository.DocumentsFolderSystem
	project types.IDV7
	trashed bool
	parent  types.NullIDV7
}

var folderColumns = []string{
	"id", "workspace", "parent", "name", "rank", "restricted", "system", "project", "created_by",
	"created_at", "updated_at", "trashed_at", "trashed_by", "integration",
}

func (f folderRow) values(id, ws types.IDV7) []any {
	now := time.Now()
	system := repository.NullDocumentsFolderSystem{}
	if f.system != "" {
		system = repository.NullDocumentsFolderSystem{DocumentsFolderSystem: f.system, Valid: true}
	}
	project := types.NullIDV7{}
	if !f.project.Zero() {
		project = types.NewNullIDV7FromIDV7(&f.project)
	}
	trashed := pgtype.Timestamptz{}
	if f.trashed {
		trashed = db.FromTime(now)
	}
	return []any{
		id,
		ws,
		f.parent,
		"F",
		"V",
		false,
		system,
		project,
		types.NullIDV7{},
		now,
		now,
		trashed,
		types.NullIDV7{},
		types.NullIDV7{},
	}
}

// expectFolder stages a SelectFolder read.
func expectFolder(q pgxmock.PgxConnIface, id, ws types.IDV7, f folderRow) {
	q.ExpectQuery("-- name: SelectFolder :one").WithArgs(id, ws).
		WillReturnRows(pgxmock.NewRows(append(append([]string{}, folderColumns...), "project_archived_at")).
			AddRow(append(f.values(id, ws), pgtype.Timestamptz{})...))
}

func Test_Instance_CreateFolder(t *testing.T) {
	ws, actor := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("at the root, last", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectSiblings(m.write, ws, types.NullIDV7{}, "V")
		m.write.ExpectQuery("-- name: InsertFolder").
			WithArgs(ws, "Specs", "k", false, types.NullIDV7{}, repository.NullDocumentsFolderSystem{},
				types.NullIDV7{}, types.NewNullIDV7FromIDV7(&actor)).
			WillReturnRows(pgxmock.NewRows(folderColumns).AddRow(folderRow{}.values(id, ws)...))
		// At the root, the workspace members view it; its creator manages it.
		expectEntry(m.write, ws, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&id),
			repository.DocumentsPrincipalWorkspaceMembers, types.NullIDV7{}, types.NullIDV7{},
			repository.DocumentsAccessLevelView, repository.DocumentsAclSourceDirect, types.NewNullIDV7FromIDV7(&actor))
		expectEntry(
			m.write,
			ws,
			types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&id),
			repository.DocumentsPrincipalUser,
			types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&actor),
			repository.DocumentsAccessLevelManage,
			repository.DocumentsAclSourceDirect,
			types.NewNullIDV7FromIDV7(&actor),
		)
		expectLive(m, documents.EventFolderCreated)
		m.write.ExpectCommit()

		created := testhelpers.WatchMetric(t, "bp_documents_folders_created_total")
		f, err := i.CreateFolder(t.Context(), ws, types.NullIDV7{}, " Specs ", &actor)
		require.NoError(t, err)
		assert.Equal(t, id, f.ID)
		created(1)
	})

	t.Run("a sibling has the name", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectSiblings(m.write, ws, types.NullIDV7{})
		m.write.ExpectQuery("-- name: InsertFolder").
			WithArgs(ws, "Specs", "V", false, types.NullIDV7{}, repository.NullDocumentsFolderSystem{},
				types.NullIDV7{}, types.NullIDV7{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		_, err := i.CreateFolder(t.Context(), ws, types.NullIDV7{}, "Specs", nil)
		require.ErrorIs(t, err, documents.ErrUsedFolderName)
	})

	t.Run("at most 10 deep", func(t *testing.T) {
		i, m := getInstance(t)
		parent := types.NewIDV7Random()
		m.write.ExpectBegin()
		chain := make([]ancestor, documents.MaxFolderDepth)
		expectAncestors(m.write, parent, ws, chain...)
		m.write.ExpectRollback()

		_, err := i.CreateFolder(t.Context(), ws, types.NewNullIDV7FromIDV7(&parent), "Deep", nil)
		require.ErrorIs(t, err, documents.ErrTooDeep)
	})

	t.Run("not in a trashed folder", func(t *testing.T) {
		i, m := getInstance(t)
		parent := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectAncestors(m.write, parent, ws, ancestor{trashed: true})
		m.write.ExpectRollback()

		_, err := i.CreateFolder(t.Context(), ws, types.NewNullIDV7FromIDV7(&parent), "Child", nil)
		require.ErrorIs(t, err, documents.ErrTrashed)
	})
}

func Test_Instance_ChangeFolder(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("system folders cannot be renamed", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectFolder(
			m.write,
			id,
			ws,
			folderRow{system: repository.DocumentsFolderSystemProject, project: types.NewIDV7Random()},
		)
		m.write.ExpectRollback()

		_, err := i.RenameFolder(t.Context(), ws, id, "Mine")
		require.ErrorIs(t, err, documents.ErrSystemFolder)
	})

	t.Run("a folder cannot move into its own subfolder", func(t *testing.T) {
		i, m := getInstance(t)
		child := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectFolder(m.write, id, ws, folderRow{})
		expectAncestors(m.write, id, ws)
		// The target's ancestors, read to check it then to find cycles.
		expectAncestors(m.write, child, ws, ancestor{}, ancestor{id: id})
		expectAncestors(m.write, child, ws, ancestor{}, ancestor{id: id})
		m.write.ExpectRollback()

		_, err := i.MoveFolder(t.Context(), ws, id, types.NewNullIDV7FromIDV7(&child), documents.Position{})
		require.ErrorIs(t, err, documents.ErrInvalidMove)
	})

	t.Run("trashing a folder trashes its tree", func(t *testing.T) {
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectFolder(m.write, id, ws, folderRow{})
		expectAncestors(m.write, id, ws)
		m.write.ExpectExec("-- name: SetFolderTreeTrashed").
			WithArgs(id, true, types.NewNullIDV7FromIDV7(&actor), pgtype.Timestamptz{}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 3))
		expectLive(m, documents.EventFolderTrashed)
		m.write.ExpectCommit()

		require.NoError(t, i.TrashFolder(t.Context(), ws, id, &actor))
	})
}

func Test_Instance_Children(t *testing.T) {
	ws := types.NewIDV7Random()
	i, m := getInstance(t)
	folder, doc := types.NewIDV7Random(), types.NewIDV7Random()

	m.read.ExpectQuery("-- name: SelectChildFolders").WithArgs(ws, types.NullIDV7{}).
		WillReturnRows(pgxmock.NewRows(append(append([]string{}, folderColumns...), "project_archived_at", "has_children")).
			AddRow(append(folderRow{}.values(folder, ws), db.FromTime(time.Now()), true)...))
	m.read.ExpectQuery("-- name: SelectChildDocuments").WithArgs(ws, types.NullIDV7{}).
		WillReturnRows(pgxmock.NewRows(append(append([]string{}, documentRowColumns...), "position", "is_link")).
			AddRow(append(docRow{ID: doc, Workspace: ws, Name: "Spec"}.values(), "k", true)...))

	folders, docs, err := i.Children(t.Context(), ws, types.NullIDV7{})
	require.NoError(t, err)
	require.Len(t, folders, 1)
	assert.True(t, folders[0].HasChildren)
	assert.True(t, folders[0].ProjectArchived)
	require.Len(t, docs, 1)
	assert.True(t, docs[0].IsLink)
	assert.Equal(t, "k", docs[0].Position)
}
