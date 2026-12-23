package projects_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var boardRowColumns = []string{
	"id",
	"project",
	"owner",
	"name",
	"shared",
	"statuses",
	"assignees",
	"include_archived",
	"include_completed",
	"created_at",
	"updated_at",
	"include_todo",
	"slug",
	"milestones",
	"sprints",
	"current_sprint",
	"labels",
}

// expectReleaseMemberBoards stages the board cleanup run when `uid`
// leaves project `pid`.
func expectReleaseMemberBoards(m mocks, pid, uid types.IDV7) {
	m.write.ExpectExec("-- name: DeleteMemberPrivateProjectBoards").
		WithArgs(pid, uid).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	m.write.ExpectExec("-- name: OrphanMemberSharedProjectBoards").
		WithArgs(pid, uid).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
}

// expectRemoveStatusFromBoards stages the board cleanup run when status
// `sid` of project `pid` is deleted.
func expectRemoveStatusFromBoards(m mocks, pid, sid types.IDV7) {
	m.write.ExpectExec("-- name: RemoveStatusFromProjectBoards").
		WithArgs(sid, pid).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
}

// expectProjectStatuses stages the project status listing used to
// validate a board's statuses.
func expectProjectStatuses(m mocks, pid types.IDV7, ids ...types.IDV7) {
	now := time.Now().UTC()
	rows := m.write.NewRows(taskStatusColumns)
	for _, id := range ids {
		rows.AddRow(
			id,
			types.NewNullIDV7FromIDV7(&pid),
			"S",
			[]types.IDV7{},
			true,
			pgtype.Text{},
			now,
			now,
			pgtype.Float8{},
			pgtype.Float8{},
			types.NullIDV7{},
			false,
		)
	}
	m.write.ExpectQuery("-- name: SelectTaskStatuses").WithArgs(pid).WillReturnRows(rows)
}

func boardRow(m mocks, b projects.Board) *pgxmock.Rows {
	now := time.Now().UTC()
	return m.write.NewRows(boardRowColumns).AddRow(
		b.ID, b.Project, b.Owner, b.Name, b.Shared, b.Statuses, b.Assignees,
		b.IncludeArchived, b.IncludeCompleted, now, now, b.IncludeTodo, b.Slug, b.Milestones, b.Sprints, b.CurrentSprint,
		[]byte(nil))
}

// expectSlugPick stages the project lock and the lookup of the slugs
// already taken for `base`, run before a board insert.
func expectSlugPick(m mocks, pid types.IDV7, base string, taken ...string) {
	expectLockProject(m, pid)
	rows := m.write.NewRows([]string{"slug"})
	for _, t := range taken {
		rows.AddRow(t)
	}
	m.write.ExpectQuery("-- name: SelectProjectBoardSlugsLike").WithArgs(pid, base).WillReturnRows(rows)
}

func Test_Instance_CreateBoard(t *testing.T) {
	pid := types.NewIDV7Random()
	owner := types.NewIDV7Random()

	t.Run("validates statuses and assignees, drops duplicates and stores the board", func(t *testing.T) {
		i, m := getInstance(t)
		s1, s2 := types.NewIDV7Random(), types.NewIDV7Random()
		alice := types.NewIDV7Random()
		bid := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectProjectStatuses(m, pid, s1, s2)
		m.write.ExpectQuery("-- name: CountProjectMembersAmong").
			WithArgs(pid, []types.IDV7{alice}).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(1)))
		expectSlugPick(m, pid, "sprint")
		m.write.ExpectQuery("-- name: InsertProjectBoard").
			WithArgs(pid, owner, "Sprint", false, []types.IDV7{s2, s1}, []types.IDV7{alice}, true, false, true, "sprint", []types.IDV7{}, []int32{}, false, []byte(nil)).
			WillReturnRows(boardRow(m, projects.Board{
				ID: bid, Project: pid, Owner: types.NewNullIDV7FromIDV7(&owner), Name: "Sprint",
				Statuses: []types.IDV7{s2, s1}, Assignees: []types.IDV7{alice}, IncludeArchived: true,
			}))
		m.write.ExpectCommit()

		out, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project:         pid,
			Owner:           owner,
			Name:            "Sprint",
			Statuses:        []types.IDV7{s2, s1, s2},
			Assignees:       []types.IDV7{alice, alice},
			IncludeArchived: true,
			IncludeTodo:     true,
		})
		require.NoError(t, err)
		assert.Equal(t, bid, out.ID)
		assert.Equal(t, []types.IDV7{s2, s1}, out.Statuses)
	})

	t.Run("no statuses nor assignees are stored as empty lists", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectSlugPick(m, pid, "all")
		m.write.ExpectQuery("-- name: InsertProjectBoard").
			WithArgs(pid, owner, "All", false, []types.IDV7{}, []types.IDV7{}, false, false, false, "all", []types.IDV7{}, []int32{}, false, []byte(nil)).
			WillReturnRows(boardRow(m, projects.Board{
				ID: types.NewIDV7Random(), Project: pid, Name: "All",
				Statuses: []types.IDV7{}, Assignees: []types.IDV7{},
			}))
		m.write.ExpectCommit()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{Project: pid, Owner: owner, Name: "All"})
		require.NoError(t, err)
	})

	t.Run("a status of another project is rejected", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectProjectStatuses(m, pid, types.NewIDV7Random())
		m.write.ExpectRollback()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "X", Statuses: []types.IDV7{types.NewIDV7Random()},
		})
		require.ErrorIs(t, err, projects.ErrInvalidBoardStatus)
	})

	t.Run("an assignee outside the project is rejected", func(t *testing.T) {
		i, m := getInstance(t)
		stranger := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CountProjectMembersAmong").
			WithArgs(pid, []types.IDV7{stranger}).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectRollback()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "X", Assignees: []types.IDV7{stranger},
		})
		require.ErrorIs(t, err, projects.ErrInvalidBoardAssignee)
	})

	t.Run("empty or too long name is rejected without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, name := range []string{"", strings.Repeat("a", projects.MaxBoardNameLength+1)} {
			_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{Project: pid, Owner: owner, Name: name})
			require.ErrorIs(t, err, projects.ErrInvalidBoardName)
		}
	})
}

func Test_Instance_GetBoard(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		i, m := getInstance(t)
		bid, pid := types.NewIDV7Random(), types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).
			WillReturnRows(m.read.NewRows(boardRowColumns).AddRow(
				bid, pid, types.NullIDV7{}, "B", true, []types.IDV7{}, []types.IDV7{},
				false, false, time.Now(), time.Now(), true, "b", []types.IDV7{}, []int32{}, false, []byte(nil)),
			)

		b, err := i.GetBoard(t.Context(), bid)
		require.NoError(t, err)
		assert.Equal(t, pid, b.Project)
		assert.True(t, b.Shared)
		assert.False(t, b.Owner.Valid)
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)
		bid := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnError(pgx.ErrNoRows)

		_, err := i.GetBoard(t.Context(), bid)
		require.ErrorIs(t, err, projects.ErrNoSuchBoard)
	})
}

func Test_Instance_ListBoards(t *testing.T) {
	i, m := getInstance(t)
	pid, viewer := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now()

	m.read.ExpectQuery("-- name: SelectProjectBoards").
		WithArgs(pid, viewer, int32(10), int32(20)).
		WillReturnRows(m.read.NewRows(append(append([]string{}, boardRowColumns...), "full_count")).
			AddRow(types.NewIDV7Random(), pid, types.NewNullIDV7FromIDV7(&viewer), "Mine", false,
				[]types.IDV7{}, []types.IDV7{}, false, false, now, now, true, "s", []types.IDV7{}, []int32{}, false, []byte(nil), int64(12)).
			AddRow(types.NewIDV7Random(), pid, types.NullIDV7{}, "Team", true,
				[]types.IDV7{}, []types.IDV7{}, false, false, now, now, true, "s", []types.IDV7{}, []int32{}, false, []byte(nil), int64(12)),
		)

	out, total, err := i.ListBoards(t.Context(), projects.ListBoardsParams{
		Project: pid, Viewer: viewer, Limit: 20, Offset: 10,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(12), total)
	require.Len(t, out, 2)
	assert.Equal(t, "Team", out[1].Name)
}

func Test_Instance_UpdateBoard(t *testing.T) {
	pid := types.NewIDV7Random()
	bid := types.NewIDV7Random()
	current := projects.Board{
		ID: bid, Project: pid, Name: "Old", Statuses: []types.IDV7{}, Assignees: []types.IDV7{},
	}

	t.Run("only supplied fields are sent, an empty list clears it", func(t *testing.T) {
		i, m := getInstance(t)
		name := "New"
		shared := true

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnRows(boardRow(m, current))
		m.write.ExpectQuery("-- name: UpdateProjectBoard").
			WithArgs(db.FromString(name), db.FromBool(true), []types.IDV7(nil), []types.IDV7{},
				pgtype.Bool{}, pgtype.Bool{}, db.FromBool(false), pgtype.Text{}, []types.IDV7(nil), []int32(nil), pgtype.Bool{}, false, []byte(nil), bid).
			WillReturnRows(boardRow(m, projects.Board{
				ID: bid, Project: pid, Name: name, Shared: true,
				Statuses: []types.IDV7{}, Assignees: []types.IDV7{},
			}))
		m.write.ExpectCommit()

		hideTodo := false
		out, err := i.UpdateBoard(t.Context(), bid, projects.UpdateBoardParams{
			Name:        &name,
			Shared:      &shared,
			Assignees:   &[]types.IDV7{},
			IncludeTodo: &hideTodo,
		})
		require.NoError(t, err)
		assert.Equal(t, "New", out.Name)
		assert.True(t, out.Shared)
	})

	t.Run("new statuses are validated against the board's project", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnRows(boardRow(m, current))
		expectProjectStatuses(m, pid)
		m.write.ExpectRollback()

		_, err := i.UpdateBoard(t.Context(), bid, projects.UpdateBoardParams{
			Statuses: &[]types.IDV7{types.NewIDV7Random()},
		})
		require.ErrorIs(t, err, projects.ErrInvalidBoardStatus)
	})

	t.Run("unknown board", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.UpdateBoard(t.Context(), bid, projects.UpdateBoardParams{})
		require.ErrorIs(t, err, projects.ErrNoSuchBoard)
	})
}

func Test_Instance_DeleteBoard(t *testing.T) {
	t.Run("deleted, and its owner told when unshared", func(t *testing.T) {
		i, m := getInstance(t)
		bid, pid, owner := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).
			WillReturnRows(boardRow(m, projects.Board{ID: bid, Project: pid, Owner: types.NewNullIDV7FromIDV7(&owner)}))
		m.write.ExpectExec("-- name: DeleteProjectBoard").WithArgs(bid).WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.live.ExpectedCalls = nil
		m.live.On("Publish", mock.Anything, mock.Anything, mock.MatchedBy(func(e projectevents.Event) bool {
			return e.Type == projects.EventBoardDeleted && e.Project == pid && len(e.Only) == 1 && e.Only[0] == owner
		})).Return(nil).Once()
		m.write.ExpectCommit()
		require.NoError(t, i.DeleteBoard(t.Context(), bid))
	})

	t.Run("unknown board", func(t *testing.T) {
		i, m := getInstance(t)
		bid := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.DeleteBoard(t.Context(), bid), projects.ErrNoSuchBoard)
	})
}

func Test_Instance_CreateBoard_Slug(t *testing.T) {
	pid := types.NewIDV7Random()
	owner := types.NewIDV7Random()

	for _, tc := range []struct {
		name  string
		board string
		base  string
		taken []string
		want  string
	}{
		{"free base is used as is", "Été 2026 / Sprint", "ete-2026-sprint", nil, "ete-2026-sprint"},
		{"a taken base gets -2", "Sprint", "sprint", []string{"sprint"}, "sprint-2"},
		{"the first free suffix is used", "Sprint", "sprint", []string{"sprint", "sprint-2", "sprint-4"}, "sprint-3"},
		{"a name without slug characters falls back to board", "🚀🚀", "board", nil, "board"},
		{"a long name is truncated, leaving room for a suffix", strings.Repeat("a", 128), strings.Repeat("a", 120), nil, strings.Repeat("a", 120)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			expectSlugPick(m, pid, tc.base, tc.taken...)
			m.write.ExpectQuery("-- name: InsertProjectBoard").
				WithArgs(pid, owner, tc.board, false, []types.IDV7{}, []types.IDV7{}, false, false, false, tc.want, []types.IDV7{}, []int32{}, false, []byte(nil)).
				WillReturnRows(boardRow(m, projects.Board{
					ID: types.NewIDV7Random(), Project: pid, Name: tc.board, Slug: tc.want,
					Statuses: []types.IDV7{}, Assignees: []types.IDV7{},
				}))
			m.write.ExpectCommit()

			out, err := i.CreateBoard(
				t.Context(),
				projects.CreateBoardParams{Project: pid, Owner: owner, Name: tc.board},
			)
			require.NoError(t, err)
			assert.Equal(t, tc.want, out.Slug)
		})
	}
}

func Test_Instance_UpdateBoard_Slug(t *testing.T) {
	pid := types.NewIDV7Random()
	bid := types.NewIDV7Random()
	current := projects.Board{
		ID: bid, Project: pid, Name: "B", Slug: "b", Statuses: []types.IDV7{}, Assignees: []types.IDV7{},
	}

	t.Run("a valid slug is stored under the project lock", func(t *testing.T) {
		i, m := getInstance(t)
		newSlug := "team-board"

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnRows(boardRow(m, current))
		expectLockProject(m, pid)
		m.write.ExpectQuery("-- name: UpdateProjectBoard").
			WithArgs(pgtype.Text{}, pgtype.Bool{}, []types.IDV7(nil), []types.IDV7(nil),
				pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, db.FromString(newSlug), []types.IDV7(nil), []int32(nil), pgtype.Bool{}, false, []byte(nil), bid).
			WillReturnRows(boardRow(m, projects.Board{
				ID: bid, Project: pid, Name: "B", Slug: newSlug, Statuses: []types.IDV7{}, Assignees: []types.IDV7{},
			}))
		m.write.ExpectCommit()

		out, err := i.UpdateBoard(t.Context(), bid, projects.UpdateBoardParams{Slug: &newSlug})
		require.NoError(t, err)
		assert.Equal(t, newSlug, out.Slug)
	})

	t.Run("an invalid slug is rejected without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, bad := range []string{"", "Team", "team board", "team--board", "-team", "team_board", strings.Repeat("a", 129)} {
			_, err := i.UpdateBoard(t.Context(), bid, projects.UpdateBoardParams{Slug: &bad})
			require.ErrorIs(t, err, projects.ErrInvalidBoardSlug, bad)
		}
	})

	t.Run("a slug used by another board of the project is rejected", func(t *testing.T) {
		i, m := getInstance(t)
		taken := "taken"

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectBoardByID").WithArgs(bid).WillReturnRows(boardRow(m, current))
		expectLockProject(m, pid)
		m.write.ExpectQuery("-- name: UpdateProjectBoard").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		_, err := i.UpdateBoard(t.Context(), bid, projects.UpdateBoardParams{Slug: &taken})
		require.ErrorIs(t, err, projects.ErrUsedBoardSlug)
	})
}
