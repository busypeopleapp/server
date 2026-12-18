package projects_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// taskWorkspace is the workspace of the projects used by task fixtures.
var taskWorkspace = types.NewIDV7Random()

// expectClaimTaskNumber stages the number claim of a task creation in
// project `pid` (of [taskWorkspace]): a cached project lookup, then
// ClaimTaskNumber handing out number 1.
func expectClaimTaskNumber(m mocks, pid types.IDV7) {
	m.store.On("Once", mock.Anything, fmt.Sprintf("project:id:%s", pid.String()),
		mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
		Run(func(args mock.Arguments) {
			dest, _ := args.Get(2).(**repository.SelectProjectByIDRow)
			*dest = &repository.SelectProjectByIDRow{Project: repository.Project{
				ID: pid, Workspace: taskWorkspace, Name: "P", Slug: "p", MilestonesEnabled: true,
			}}
		}).
		Return(nil).Once()
	m.write.ExpectQuery("-- name: ClaimTaskNumber").
		WithArgs(taskWorkspace).
		WillReturnRows(m.write.NewRows([]string{"number"}).AddRow(int64(1)))
}

func TestParseTaskNumber(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int64
	}{{"123", 123}, {"#123", 123}, {"  #7 ", 7}, {"1", 1}} {
		got, ok := projects.ParseTaskNumber(tc.in)
		require.True(t, ok, tc.in)
		assert.Equal(t, tc.want, got, tc.in)
	}
	for _, bad := range []string{"", "#", "0", "#0", "-3", "+3", "12a", "a12", "1 2", "##12", "99999999999999999999"} {
		_, ok := projects.ParseTaskNumber(bad)
		assert.False(t, ok, bad)
	}
}

func Test_Instance_GetTaskByNumber(t *testing.T) {
	pid, tid := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("found in the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectTaskByNumber").
			WithArgs(taskWorkspace, int64(42)).
			WillReturnRows(m.read.NewRows(taskSelectRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{},
					taskWorkspace, int64(42), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(2), int64(0), int64(0)),
			)

		out, err := i.GetTaskByNumber(t.Context(), taskWorkspace, 42)
		require.NoError(t, err)
		assert.Equal(t, tid, out.ID)
		assert.Equal(t, int64(42), out.Number)
		assert.Equal(t, pid, out.Project)
		assert.Equal(t, int64(2), out.SubTasksCount)
	})

	t.Run("unknown number", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectTaskByNumber").
			WithArgs(taskWorkspace, int64(9)).
			WillReturnError(pgx.ErrNoRows)

		_, err := i.GetTaskByNumber(t.Context(), taskWorkspace, 9)
		require.ErrorIs(t, err, projects.ErrNoSuchTask)
	})
}
