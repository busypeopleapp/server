package workspaces_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_WorkHours(t *testing.T) {
	wsID, admin, boss := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("every day is listed, with the restrictions", func(t *testing.T) {
		r, m := getInstance(t)
		m.workHours.EXPECT().Get(t.Context(), wsID).Return(workhours.WorkHours{
			TimeZone: "Europe/Paris", Schedule: workhours.DefaultSchedule(),
			Restricted: map[workhours.Feature]bool{workhours.Chat: true},
		}, nil).Once()
		var in workspaces.GetWorkHoursInput
		in.WorkspaceID = wsID
		resp, err := r.HandleGetWorkHours(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkHoursOutput)
		require.True(t, ok)
		assert.Len(t, out.Schedule, 7)
		assert.Equal(t, []workspaces.WorkRange{{Start: "08:00", End: "20:00"}}, out.Schedule["monday"])
		assert.Empty(t, out.Schedule["sunday"])
		assert.True(t, out.Restrictions.Chat)
		assert.NotNil(t, out.Exempt)
	})

	t.Run("the defaults pass the output check: nothing restricted, nobody exempt", func(t *testing.T) {
		r, m := getInstance(t)
		m.workHours.EXPECT().Get(t.Context(), wsID).Return(workhours.WorkHours{
			TimeZone: "UTC", Schedule: workhours.DefaultSchedule(), Restricted: map[workhours.Feature]bool{},
		}, nil).Once()
		var in workspaces.GetWorkHoursInput
		in.WorkspaceID = wsID
		resp, err := r.HandleGetWorkHours(t.Context(), in)
		require.NoError(t, err)
		require.NoError(t, rest.Validator.Struct(resp.Response))
	})

	put := func(t *testing.T, schedule map[string][]workspaces.WorkRange) workspaces.PutWorkHoursInput {
		var in workspaces.PutWorkHoursInput
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, admin)
		in.Schedule = schedule
		in.Exempt = []types.IDV7{boss}
		return in
	}

	t.Run("a day split in two, an exempt member", func(t *testing.T) {
		r, m := getInstance(t)
		m.workHours.EXPECT().Set(t.Context(), wsID, mock.MatchedBy(func(s workhours.Schedule) bool {
			return len(s[time.Monday]) == 2 && s[time.Monday][1] == workhours.Range{Start: 840, End: 1200}
		}), []types.IDV7{boss}, admin).Return(workhours.WorkHours{TimeZone: "UTC"}, nil).Once()
		_, err := r.HandlePutWorkHours(t.Context(), put(t, map[string][]workspaces.WorkRange{
			"monday": {{Start: "08:00", End: "12:00"}, {Start: "14:00", End: "20:00"}},
		}))
		require.NoError(t, err)
	})

	t.Run("bad days and bad members are 422", func(t *testing.T) {
		r, m := getInstance(t)
		_, err := r.HandlePutWorkHours(t.Context(), put(t, map[string][]workspaces.WorkRange{
			"funday": {{Start: "08:00", End: "12:00"}},
		}))
		assert.Equal(t, resterrors.InvalidRequest, restErrType(t, err))

		m.workHours.EXPECT().Set(t.Context(), wsID, mock.Anything, mock.Anything, admin).
			Return(workhours.WorkHours{}, workhours.ErrInvalidExempt).Once()
		_, err = r.HandlePutWorkHours(t.Context(), put(t, map[string][]workspaces.WorkRange{}))
		assert.Equal(t, resterrors.InvalidRequest, restErrType(t, err))
	})
}

func restErrType(t *testing.T, err error) resterrors.ErrorType {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "not a REST error: %v", err)
	return restErr.Type
}
