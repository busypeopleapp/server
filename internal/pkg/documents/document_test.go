package documents_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/plans"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// documentRowColumns matches RETURNING * on documents. Brittle on schema
// drift by design.
var documentRowColumns = []string{
	"id", "project", "name", "created_by", "created_at", "updated_at", "archived_at",
	"workspace", "profile", "folder", "rank", "restricted", "trashed_at", "trashed_by",
	"created_via_app", "created_via_app_name", "updated_via_app", "updated_via_app_name",
}

// documentListColumns extends documentRowColumns with the COUNT(1) OVER()
// window value used by SelectDocuments for paginated totals.
var documentListColumns = append(append([]string{}, documentRowColumns...), "full_count")

// docRow is a documents row.
type docRow struct {
	ID        types.IDV7
	Workspace types.IDV7
	Project   types.NullIDV7
	Folder    types.NullIDV7
	Profile   repository.DocumentProfile
	Name      string
	Trashed   bool
}

// values lists a row's columns, in documentRowColumns order.
func (r docRow) values() []any {
	now := time.Now().UTC()
	profile := r.Profile
	if profile == "" {
		profile = repository.DocumentProfilePage
	}
	trashed := pgtype.Timestamptz{}
	if r.Trashed {
		trashed = db.FromTime(now)
	}
	return []any{
		r.ID, r.Project, r.Name, types.NullIDV7{}, now, now, pgtype.Timestamptz{},
		r.Workspace, profile, r.Folder, "V", false, trashed, types.NullIDV7{},
		types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{},
	}
}

func (r docRow) rows() *pgxmock.Rows {
	return pgxmock.NewRows(documentRowColumns).AddRow(r.values()...)
}

// expectNoQuota wires the workspace mock so the quota pre-check exits
// early: the workspace has no plan.
func expectNoQuota(t testing.TB, m mocks, ws types.IDV7) {
	t.Helper()
	w := wsMocks.NewWorkspace(t)
	w.On("Plan").Return(types.NullIDV7{}).Maybe()
	m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
}

// expectSiblings stages the siblings of a folder, as ranks.
func expectSiblings(q pgxmock.PgxConnIface, ws types.IDV7, folder types.NullIDV7, ranks ...string) {
	rows := pgxmock.NewRows([]string{"id", "kind", "rank"})
	for _, r := range ranks {
		rows.AddRow(types.NewIDV7Random(), "document", r)
	}
	q.ExpectQuery("-- name: SelectSiblings").WithArgs(ws, folder).WillReturnRows(rows)
}

// expectEntry stages one access entry insert on a page or a folder.
func expectEntry(
	q pgxmock.PgxConnIface,
	ws types.IDV7,
	document, folder types.NullIDV7,
	principal repository.DocumentsPrincipal,
	project types.NullIDV7,
	user types.NullIDV7,
	level repository.DocumentsAccessLevel,
	source repository.DocumentsAclSource,
	actor types.NullIDV7,
) {
	q.ExpectExec("-- name: InsertAccessEntry").
		WithArgs(ws, principal, level, source, document, folder, user, types.NullIDV7{}, project, types.NullIDV7{},
			actor).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

// expectLive stages one live event of a type, on the documents channel.
func expectLive(m mocks, eventType string) {
	m.broker.On("Publish", mock.Anything, broker.ChannelDocuments,
		mock.MatchedBy(func(msg *messages.DocumentEvent) bool { return msg.EventType == eventType }),
		mock.Anything, mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

// expectLiveData stages one live event of a type whose data matches.
func expectLiveData(m mocks, eventType string, match func(documents.LiveEvent) bool) {
	m.broker.On("Publish", mock.Anything, broker.ChannelDocuments,
		mock.MatchedBy(func(msg *messages.DocumentEvent) bool {
			var e documents.LiveEvent
			return msg.EventType == eventType && json.Unmarshal(msg.Data, &e) == nil && match(e)
		}),
		mock.Anything, mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

// expectPublish stages one broker publish of a message type.
func expectPublish(m mocks, msgType messages.Type) {
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg messages.Message) bool { return msg.GetType() == msgType }),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func Test_Instance_Create(t *testing.T) {
	ws, actor := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a page at the root, owned by its creator", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectNoQuota(t, m, ws)
		expectSiblings(m.write, ws, types.NullIDV7{}, "V")
		m.write.ExpectQuery("-- name: InsertDocument").
			WithArgs(ws, "k", repository.DocumentProfilePage, "Spec", types.NullIDV7{}, types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(docRow{ID: id, Workspace: ws, Name: "Spec"}.rows())
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WithArgs(id, int32(1), []byte(`{}`), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(versionRowColumns).
				AddRow(types.NewIDV7Random(), id, int32(1), []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			)
		m.write.ExpectExec("-- name: InsertDocumentOwner").WithArgs(id, actor).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		// At the root, the workspace members view it.
		expectEntry(m.write, ws, types.NewNullIDV7FromIDV7(&id), types.NullIDV7{},
			repository.DocumentsPrincipalWorkspaceMembers, types.NullIDV7{}, types.NullIDV7{},
			repository.DocumentsAccessLevelView, repository.DocumentsAclSourceDirect, types.NewNullIDV7FromIDV7(&actor))
		expectPublish(m, messages.TypeDocumentCreated)
		expectLive(m, documents.EventDocumentCreated)
		// The page is linked to no project: no activity.
		m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"project"}))
		m.write.ExpectCommit()

		created := testhelpers.WatchMetric(t, "bp_documents_documents_created_total")
		d, err := i.Create(t.Context(), documents.CreateParams{Workspace: ws, Name: " Spec ", Actor: &actor})
		require.NoError(t, err)
		assert.Equal(t, id, d.ID)
		assert.True(t, d.IsPage())
		created(1)
	})

	t.Run("a page in a project's folder is linked to the project", func(t *testing.T) {
		i, m := getInstance(t)
		id, folder, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		folderID := types.NewNullIDV7FromIDV7(&folder)

		m.write.ExpectBegin()
		expectNoQuota(t, m, ws)
		expectAncestors(m.write, folder, ws, ancestor{project: project})
		expectFolder(m.write, folder, ws, folderRow{system: "project", project: project})
		expectSiblings(m.write, ws, folderID)
		m.write.ExpectQuery("-- name: InsertDocument").
			WithArgs(ws, "V", repository.DocumentProfilePage, "Spec", folderID, types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(docRow{ID: id, Workspace: ws, Folder: folderID, Name: "Spec"}.rows())
		m.write.ExpectQuery("-- name: InsertDocumentVersion").
			WillReturnRows(pgxmock.NewRows(versionRowColumns).
				AddRow(types.NewIDV7Random(), id, int32(1), []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
			).
			WithArgs(id, int32(1), []byte(`{}`), types.NullIDV7{}, pgtype.Text{}, types.NewNullIDV7FromIDV7(&actor))
		m.write.ExpectExec("-- name: InsertDocumentOwner").WithArgs(id, actor).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectExec("-- name: InsertDocumentProject").
			WithArgs(id, project, types.NewNullIDV7FromIDV7(&actor)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		// The project's members view it.
		expectEntry(m.write, ws, types.NewNullIDV7FromIDV7(&id), types.NullIDV7{},
			repository.DocumentsPrincipalProjectMembers, types.NewNullIDV7FromIDV7(&project), types.NullIDV7{},
			repository.DocumentsAccessLevelView, repository.DocumentsAclSourceProjectLink,
			types.NewNullIDV7FromIDV7(&actor))
		expectPublish(m, messages.TypeDocumentCreated)
		expectLive(m, documents.EventDocumentCreated)
		m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"project"}).AddRow(project))
		m.projects.On("RecordActivity", mock.Anything, mock.MatchedBy(func(p projectsPkg.RecordActivityParams) bool {
			return p.Project == project && p.SubjectID == id && p.Action == repository.ProjectActivityActionCreate
		}), mock.Anything).Return(projectsPkg.Activity{}, nil).Once()
		m.write.ExpectCommit()

		_, err := i.Create(t.Context(), documents.CreateParams{
			Workspace: ws, Folder: folderID, Name: "Spec", Actor: &actor,
		})
		require.NoError(t, err)
	})

	t.Run("nothing is created directly in /projects", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectNoQuota(t, m, ws)
		expectAncestors(m.write, folder, ws, ancestor{system: "projects"})
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), documents.CreateParams{
			Workspace: ws, Folder: types.NewNullIDV7FromIDV7(&folder), Name: "Spec",
		})
		require.ErrorIs(t, err, documents.ErrSystemFolder)
	})

	t.Run("nothing is created in an archived project's folder", func(t *testing.T) {
		i, m := getInstance(t)
		folder := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectNoQuota(t, m, ws)
		expectAncestors(m.write, folder, ws, ancestor{project: types.NewIDV7Random(), archived: true})
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), documents.CreateParams{
			Workspace: ws, Folder: types.NewNullIDV7FromIDV7(&folder), Name: "Spec",
		})
		require.ErrorIs(t, err, projectsPkg.ErrProjectArchived)
	})

	t.Run("quota reached", func(t *testing.T) {
		i, m := getInstance(t)
		planID := types.NewIDV7Random()
		w := wsMocks.NewWorkspace(t)
		w.On("Plan").Return(types.NewNullIDV7FromIDV7(&planID)).Maybe()

		m.write.ExpectBegin()
		m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
		m.plans.On("Get", mock.Anything, planID, mock.Anything).
			Return(plans.PlanFromDB(&repository.Plan{Documents: db.FromInt4(1)}), nil).Once()
		m.write.ExpectQuery("-- name: CountWorkspaceDocuments").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectRollback()

		_, err := i.Create(t.Context(), documents.CreateParams{Workspace: ws, Name: "Spec"})
		require.ErrorIs(t, err, documents.ErrQuota)
	})

	t.Run("names are required and bounded", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, name := range []string{"  ", strings.Repeat("a", documents.MaxDocumentNameLength+1)} {
			_, err := i.Create(t.Context(), documents.CreateParams{Workspace: ws, Name: name})
			require.ErrorIs(t, err, documents.ErrInvalidDocumentName)
		}
	})
}

func Test_Instance_CreateDescription(t *testing.T) {
	ws, project, actor, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	i, m := getInstance(t)
	p := projectsMocks.NewProject(t)
	p.On("Workspace").Return(ws).Maybe()
	m.projects.On("Get", mock.Anything, project, mock.Anything).Return(p, nil).Once()
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: InsertDocument").
		WithArgs(ws, "", repository.DocumentProfileTaskDescription, "", types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&project), types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(docRow{
			ID: id, Workspace: ws, Project: types.NewNullIDV7FromIDV7(&project),
			Profile: repository.DocumentProfileTaskDescription,
		}.rows())
	m.write.ExpectQuery("-- name: InsertDocumentVersion").
		WithArgs(id, int32(1), []byte(`{}`), types.NullIDV7{}, pgtype.Text{}, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows(versionRowColumns).
			AddRow(types.NewIDV7Random(), id, int32(1), []byte(`{}`), time.Now(), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}),
		)
	expectPublish(m, messages.TypeDocumentCreated)
	m.write.ExpectCommit()

	d, err := i.CreateDescription(t.Context(), project, documents.ProfileTaskDescription, &actor)
	require.NoError(t, err)
	assert.False(t, d.IsPage())

	_, err = i.CreateDescription(t.Context(), project, documents.ProfilePage, &actor)
	require.Error(t, err, "only description profiles")
}

func Test_Instance_Get(t *testing.T) {
	id := types.NewIDV7Random()

	t.Run("found", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: types.NewIDV7Random(), Name: "Spec"}.rows())
		d, err := i.Get(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, "Spec", d.Name)
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).WillReturnError(pgx.ErrNoRows)
		_, err := i.Get(t.Context(), id)
		require.ErrorIs(t, err, documents.ErrNoSuchDocument)
	})
}

func Test_Instance_Update(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("renames a page", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: ws, Name: "Spec"}.rows())
		m.write.ExpectQuery("-- name: UpdateDocument").WithArgs(id, db.FromString("Plan")).
			WillReturnRows(docRow{ID: id, Workspace: ws, Name: "Plan"}.rows())
		expectPublish(m, messages.TypeDocumentUpdated)
		expectLive(m, documents.EventDocumentRenamed)
		m.write.ExpectCommit()

		d, err := i.Update(t.Context(), id, documents.UpdateParams{Name: new("Plan")})
		require.NoError(t, err)
		assert.Equal(t, "Plan", d.Name)
	})

	t.Run("a trashed page cannot change", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
			WillReturnRows(docRow{ID: id, Workspace: ws, Name: "Spec", Trashed: true}.rows())
		m.write.ExpectRollback()

		_, err := i.Update(t.Context(), id, documents.UpdateParams{Name: new("Plan")})
		require.ErrorIs(t, err, documents.ErrTrashed)
	})
}

func Test_Instance_Delete(t *testing.T) {
	ws, id := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(id).
		WillReturnRows(docRow{ID: id, Workspace: ws, Name: "Spec"}.rows())
	m.write.ExpectExec("-- name: DeleteDocument").WithArgs(id).WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectPublish(m, messages.TypeDocumentDeleted)
	expectLive(m, documents.EventDocumentDeleted)
	m.write.ExpectCommit()

	deleted := testhelpers.WatchMetric(t, "bp_documents_documents_deleted_total")
	require.NoError(t, i.Delete(t.Context(), id, nil))
	deleted(1)
}

func Test_Instance_List(t *testing.T) {
	ws, project := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.read.ExpectQuery("-- name: SelectDocuments").
		WithArgs(ws, int32(20), int32(0), types.NewNullIDV7FromIDV7(&project), types.NullIDV7{}, types.NullIDV7{},
			db.FromString("sp"),
			repository.NullDocumentStatus{}, []types.IDV7(nil), []types.IDV7(nil), []byte(nil), types.NullIDV7{}, true, []types.IDV7(nil), types.IDV7{}, []types.IDV7(nil), []types.IDV7(nil), []types.IDV7(nil),
			[]types.IDV7(nil)).
		WillReturnRows(pgxmock.NewRows(documentListColumns).
			AddRow(append(docRow{ID: types.NewIDV7Random(), Workspace: ws, Name: "Spec"}.values(), int64(3))...))

	list, total, err := i.List(t.Context(), documents.ListParams{
		Workspace: ws, Project: &project, Name: new("sp"), Limit: 20,
	})
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, int64(3), total)
}

// expectActivityDocument stages the activity of a page linked to project
// `pid`: its projects are read, then the activity is recorded there.
func expectActivityDocument(
	t testing.TB, m mocks,
	docID, pid, actor types.IDV7,
	action repository.ProjectActivityAction,
) {
	t.Helper()
	m.write.ExpectQuery("-- name: SelectDocumentProjects").WithArgs(docID).
		WillReturnRows(pgxmock.NewRows([]string{"project"}).AddRow(pid))
	m.projects.On("RecordActivity", mock.Anything, mock.MatchedBy(func(p projectsPkg.RecordActivityParams) bool {
		return p.User == actor && p.Project == pid && p.Subject == repository.ProjectActivitySubjectDocument &&
			p.SubjectID == docID && p.Action == action
	}), mock.Anything).Return(projectsPkg.Activity{}, nil).Once()
}
