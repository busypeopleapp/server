package home_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/home"
	"busypeople.tech/server/pkg/types"
)

// passThrough makes the cache load, through JSON as the store does.
func passThrough(t *testing.T, m *mocks, key string) {
	t.Helper()
	m.store.On("Once", mock.Anything, key, mock.Anything, home.PulseCacheTTL, mock.Anything).
		Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		data, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(data, args.Get(2)))
	}).Once()
}

func Test_Resource_Pulse(t *testing.T) {
	ws, me, pid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	tokyo, errLoc := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, errLoc)
	// A Monday midnight in Tokyo, and the next.
	isWeekBound := mock.MatchedBy(func(at time.Time) bool {
		local := at.In(tokyo)
		return local.Weekday() == time.Monday && local.Hour() == 0 && local.Minute() == 0
	})

	t.Run("each figure from its source, the week in the caller's time zone", func(t *testing.T) {
		r, m := getInstance(t)
		passThrough(t, m, "home:pulse:"+ws.String()+":"+me.String())
		m.workHours.On("Location", mock.Anything, ws, mock.Anything).Return(tokyo, nil).Once()
		sprint := projects.Sprint{
			Number: 3, StartDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
			EndDate: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC), TasksCount: 8, DoneTasksCount: 5,
		}
		m.projects.On("Pulse", mock.Anything, ws, me, isWeekBound, isWeekBound, home.PulseProjects).
			Return(projects.PulseFigures{OpenTasks: 12, DoneThisWeek: 4, Projects: []projects.PulseProject{
				{ID: pid, Name: "Web", Slug: "web", OpenTasks: 7, Sprint: &sprint},
				{ID: types.NewIDV7Random(), Name: "Ops", Slug: "ops", OpenTasks: 5},
			}}, nil).Once()
		m.documents.On("Counts", mock.Anything, ws, documents.Viewer{User: me}, mock.Anything).
			Return(documents.Counts{InReview: 2}, nil).Once()
		m.calendars.On("Stats", mock.Anything, ws, calendars.PeriodWeek, isWeekBound, "Asia/Tokyo",
			calendars.Actor{User: me}).Return(calendars.PeriodStats{Events: 6}, nil).Once()

		resp, err := r.HandleGetPulse(
			t.Context(),
			home.PulseInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false)},
		)
		require.NoError(t, err)
		out, ok := resp.Response.(home.PulseOutput)
		require.True(t, ok)
		assert.Equal(t, uint64(12), out.OpenTasks)
		assert.Equal(t, uint64(4), out.DoneThisWeek)
		assert.Equal(t, uint64(2), out.ReviewsWaiting)
		assert.Equal(t, uint64(6), out.EventsThisWeek)
		require.Len(t, out.Projects, 2)
		assert.Equal(t, &home.PulseSprintOutput{
			Number: 3, StartDate: "2026-11-30", EndDate: "2026-12-13", DoneTasksCount: 5, TasksCount: 8,
		}, out.Projects[0].Sprint)
		assert.Nil(t, out.Projects[1].Sprint, "sprints off")
	})

	t.Run("calendars off count no events", func(t *testing.T) {
		r, m := getInstance(t)
		passThrough(t, m, "home:pulse:"+ws.String()+":"+me.String())
		m.workHours.On("Location", mock.Anything, ws, mock.Anything).Return(time.UTC, nil).Once()
		m.projects.On("Pulse", mock.Anything, ws, me, mock.Anything, mock.Anything, home.PulseProjects).
			Return(projects.PulseFigures{}, nil).Once()
		m.documents.On("Counts", mock.Anything, ws, mock.Anything, mock.Anything).Return(documents.Counts{}, nil).Once()
		m.calendars.On("Stats", mock.Anything, ws, calendars.PeriodWeek, mock.Anything, "UTC", mock.Anything).
			Return(calendars.PeriodStats{}, calendars.ErrDisabled).Once()

		resp, err := r.HandleGetPulse(
			t.Context(),
			home.PulseInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false)},
		)
		require.NoError(t, err)
		out, ok := resp.Response.(home.PulseOutput)
		require.True(t, ok)
		assert.Zero(t, out.EventsThisWeek)
		assert.Equal(t, []home.PulseProjectOutput{}, out.Projects)
	})
}
