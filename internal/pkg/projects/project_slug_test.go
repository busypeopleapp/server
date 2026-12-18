package projects_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var projectRowColumns = []string{
	"id",
	"name",
	"description",
	"workspace",
	"created_at",
	"updated_at",
	"lucide_icon",
	"private",
	"slug",
	"milestones_enabled",
	"sprints_enabled",
	"sprint_start_day",
	"sprint_length_days",
	"sprint_begin_date",
	"current_sprint", "archived_at", "project_group", "statuses_from_group",
}

func uniqueViolationOn(constraint string) error {
	return &pgconn.PgError{Code: pgerrcode.UniqueViolation, ConstraintName: constraint}
}

func Test_Instance_Create_Slug(t *testing.T) {
	t.Run("a taken slug gets the first free suffix", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectNoQuotaWorkspace(t, m, wsID)
		expectProjectSlugPick(m, wsID, "ete-2026", "ete-2026")
		m.write.ExpectQuery("-- name: InsertProject").
			WithArgs("Été 2026", wsID, pgtype.Text{}, pgtype.Text{}, false, "ete-2026-2", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
			WillReturnRows(m.write.NewRows(projectRowColumns).
				AddRow(pid, "Été 2026", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "ete-2026-2", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectCreated(t, m, pid, wsID)
		expectAdminLogProjectCreated(t, m, pid, nil)
		expectDefaultTaskStatusSeeds(t, m, pid)
		m.write.ExpectCommit()

		p, err := i.Create(t.Context(), projects.CreateParams{Name: "Été 2026", Workspace: wsID})
		require.NoError(t, err)
		assert.Equal(t, "ete-2026-2", p.Slug())
	})

	for _, tc := range []struct {
		constraint string
		want       error
	}{
		{"projects_workspace_slug_unique", projects.ErrUsedSlug},
		{"projects_name_workspace_unique", projects.ErrUsedName},
	} {
		t.Run("a violation of "+tc.constraint+" is reported as such", func(t *testing.T) {
			i, m := getInstance(t)
			wsID := types.NewIDV7Random()

			m.write.ExpectBegin()
			expectNoQuotaWorkspace(t, m, wsID)
			expectProjectSlugPick(m, wsID, "plan")
			m.write.ExpectQuery("-- name: InsertProject").
				WithArgs("Plan", wsID, pgtype.Text{}, pgtype.Text{}, false, "plan", false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, types.NullIDV7{}).
				WillReturnError(uniqueViolationOn(tc.constraint))
			m.write.ExpectRollback()

			_, err := i.Create(t.Context(), projects.CreateParams{Name: "Plan", Workspace: wsID})
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func Test_Instance_Update_Slug(t *testing.T) {
	pDB := testhelpers.GetTestDBProject(t)
	pid, wsID := pDB.ID, pDB.Workspace

	// expectLockProjectWorkspace stages the read of the project and the
	// lock of its workspace, taken before a slug change.
	expectLockProjectWorkspace := func(m mocks) {
		m.write.ExpectQuery("-- name: SelectProjectByID").
			WithArgs(pid).
			WillReturnRows(m.write.NewRows(testhelpers.ProjectByIDRowColumns).
				AddRow(pid, pDB.Name, pgtype.Text{}, wsID, pDB.CreatedAt, pDB.UpdatedAt, pgtype.Text{}, false, pDB.Slug, false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false,
					int64(0), int64(0), int64(0)),
			)
		m.write.ExpectExec("-- name: LockWorkspaceProjects").
			WithArgs(wsID).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
	}

	t.Run("a valid slug is stored under the workspace lock", func(t *testing.T) {
		i, m := getInstance(t)
		newSlug := "new-slug"
		actor := types.NewIDV7Random()
		now := time.Now().UTC()

		m.write.ExpectBegin()
		expectLockProjectWorkspace(m)
		m.write.ExpectQuery("-- name: UpdateProject").
			WithArgs(pid, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, db.FromString(newSlug), pgtype.Bool{}, pgtype.Bool{}, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}).
			WillReturnRows(m.write.NewRows(projectRowColumns).
				AddRow(pid, pDB.Name, pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, newSlug, false, false, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), nil, nil, false),
			)
		expectBrokerProjectUpdated(t, m, pid, wsID)
		expectAdminLogProjectUpdated(t, m, pid, &actor)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pid.String())).Return().Once()
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pid)

		_, err := i.Update(t.Context(), pid, projects.UpdateParams{Slug: &newSlug, Admin: &actor})
		require.NoError(t, err)
	})

	t.Run("an invalid slug is rejected without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, bad := range []string{"", "Bad", "bad slug", "bad--slug", "-bad"} {
			_, err := i.Update(t.Context(), pid, projects.UpdateParams{Slug: &bad})
			require.ErrorIs(t, err, projects.ErrInvalidSlug, bad)
		}
	})

	t.Run("a slug used by another project of the workspace is ErrUsedSlug", func(t *testing.T) {
		i, m := getInstance(t)
		taken := "taken"

		m.write.ExpectBegin()
		expectLockProjectWorkspace(m)
		m.write.ExpectQuery("-- name: UpdateProject").
			WithArgs(pid, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Bool{}, db.FromString(taken), pgtype.Bool{}, pgtype.Bool{}, pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}).
			WillReturnError(uniqueViolationOn("projects_workspace_slug_unique"))
		m.write.ExpectRollback()

		_, err := i.Update(t.Context(), pid, projects.UpdateParams{Slug: &taken})
		require.ErrorIs(t, err, projects.ErrUsedSlug)
	})
}

func Test_Instance_GetBySlug(t *testing.T) {
	pDB := testhelpers.GetTestDBProject(t)

	t.Run("resolves the slug in the workspace then loads the project", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectIDBySlug").
			WithArgs(pDB.Workspace, "test-project").
			WillReturnRows(m.read.NewRows([]string{"id"}).AddRow(pDB.ID))
		testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

		p, err := i.GetBySlug(t.Context(), pDB.Workspace, "test-project")
		require.NoError(t, err)
		assert.Equal(t, pDB.ID, p.ID())
		assert.Equal(t, "test-project", p.Slug())
	})

	t.Run("unknown slug is ErrNoSuchProject", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectIDBySlug").
			WithArgs(pDB.Workspace, "nope").
			WillReturnError(pgx.ErrNoRows)

		_, err := i.GetBySlug(t.Context(), pDB.Workspace, "nope")
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})
}

func Test_Instance_GetBoardBySlug(t *testing.T) {
	pid := types.NewIDV7Random()

	t.Run("found", func(t *testing.T) {
		i, m := getInstance(t)
		bid := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectProjectBoardBySlug").
			WithArgs(pid, "sprint").
			WillReturnRows(m.read.NewRows(boardRowColumns).AddRow(
				bid, pid, types.NullIDV7{}, "Sprint", false, []types.IDV7{}, []types.IDV7{},
				false, false, time.Now(), time.Now(), true, "sprint", []types.IDV7{}, []int32{}, false, []byte(nil)),
			)

		b, err := i.GetBoardBySlug(t.Context(), pid, "sprint")
		require.NoError(t, err)
		assert.Equal(t, bid, b.ID)
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectBoardBySlug").
			WithArgs(pid, "nope").
			WillReturnError(pgx.ErrNoRows)

		_, err := i.GetBoardBySlug(t.Context(), pid, "nope")
		require.ErrorIs(t, err, projects.ErrNoSuchBoard)
	})
}
