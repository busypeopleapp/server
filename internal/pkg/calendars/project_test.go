package calendars_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func TestInstance_ProjectEvents(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)

	project := func(t *testing.T, private bool) *projectsMocks.Project {
		t.Helper()
		p := projectsMocks.NewProject(t)
		p.On("Workspace").Return(ws).Maybe()
		p.On("Private").Return(private).Maybe()
		p.On("ID").Return(id).Maybe()
		return p
	}

	t.Run("a private project's calendar is its members'", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		p := project(t, true)
		p.On("IsMember", mock.Anything, me).Return(false, nil).Once()
		m.projects.On("Get", mock.Anything, id).Return(p, nil).Once()
		_, err := i.ProjectEvents(t.Context(), ws, id, from, to, calendars.Actor{User: me})
		require.ErrorIs(t, err, calendars.ErrNoSuchProject)
	})

	t.Run("due dates and sprints, by start", func(t *testing.T) {
		i, m := getInstance(t)
		enabled(m, ws, true)
		p := project(t, false)
		begin := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) // a Monday
		p.On("MilestonesEnabled").Return(true).Once()
		p.On("Sprints").Return(projects.SprintSettings{
			Enabled: true, StartDay: new(time.Monday), LengthDays: new(int32(14)), BeginDate: &begin, Current: 3,
		}).Once()
		m.projects.On("Get", mock.Anything, id).Return(p, nil).Once()
		due := from.Add(10 * 24 * time.Hour)
		m.projects.On("ListMilestones", mock.Anything, id).Return([]projects.Milestone{
			{ID: types.NewIDV7Random(), Name: "Beta", DueDate: &due},
			{ID: types.NewIDV7Random(), Name: "Later", DueDate: new(to.AddDate(0, 1, 0))},
		}, nil).Once()
		task := projects.Task{ID: types.NewIDV7Random(), Number: 42, Name: "Ship it", DueDate: new(from.Add(time.Hour)),
			CompletedAt: new(from)}
		m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(p projects.ListTasksParams) bool {
			return p.Project == id && p.DueAfter.Equal(from)
		})).Return([]projects.Task{task}, int64(1), nil).Once()

		items, err := i.ProjectEvents(t.Context(), ws, id, from, to, calendars.Actor{User: me})
		require.NoError(t, err)
		var kinds []calendars.ProjectItemKind
		for _, it := range items {
			kinds = append(kinds, it.Kind)
		}
		// Sprints 3 (Nov 30 – Dec 13), 4 and 5 overlap December, with the
		// task and the milestone; sprint 2 (Nov 16 – 29) does not.
		assert.Equal(t, []calendars.ProjectItemKind{
			calendars.ProjectItemSprint, calendars.ProjectItemTask, calendars.ProjectItemMilestone,
			calendars.ProjectItemSprint, calendars.ProjectItemSprint,
		}, kinds)
		assert.Equal(t, int64(3), items[0].Number)
		assert.False(t, items[0].Done, "sprint 3 is the current one")
		assert.True(t, items[0].AllDay)
		assert.Equal(t, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), items[0].End)
		assert.True(t, items[1].Done)
		assert.Equal(t, int64(42), items[1].Number)
	})
}
