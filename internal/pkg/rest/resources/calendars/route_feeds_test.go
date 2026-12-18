package calendars_test

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Feeds(t *testing.T) {
	ws, me, cal, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a new feed gives its URL once", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().CreateFeed(mock.Anything, ws, module.FeedTarget{Calendar: &cal}, module.Actor{User: me}).
			Return(module.Feed{Calendar: &cal, CreatedAt: time.Now()}, "tok", nil).Once()
		resp, err := r.HandlePostFeed(t.Context(), calendars.CalendarInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: cal,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(calendars.FeedOutput)
		require.True(t, ok)
		require.NotNil(t, out.URL)
		assert.Equal(t, "https://api.example.com/calendars/feeds/tok.ics", *out.URL)

		m.EXPECT().Feed(mock.Anything, ws, module.FeedTarget{Project: &project}, module.Actor{User: me}).
			Return(module.Feed{Project: &project}, nil).Once()
		resp, err = r.HandleGetProjectFeed(t.Context(), calendars.ProjectFeedInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Project: project,
		})
		require.NoError(t, err)
		out, ok = resp.Response.(calendars.FeedOutput)
		require.True(t, ok)
		assert.Nil(t, out.URL, "the URL is not kept")
	})

	t.Run("calendar apps get iCalendar, or 404", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().FeedContent(mock.Anything, "tok").Return([]byte("BEGIN:VCALENDAR"), nil).Once()
		resp, err := r.HandleGetFeedContent(t.Context(), calendars.GetFeedContentInput{Token: "tok.ics"})
		require.NoError(t, err)
		assert.Equal(t, "text/calendar; charset=utf-8", resp.ContentType)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, "BEGIN:VCALENDAR", string(body))

		m.EXPECT().FeedContent(mock.Anything, "gone").Return(nil, module.ErrNoSuchFeed).Once()
		_, err = r.HandleGetFeedContent(t.Context(), calendars.GetFeedContentInput{Token: "gone"})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})

	t.Run("no feed is made when the plan does not include calendar sync", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().CreateFeed(mock.Anything, ws, module.FeedTarget{Project: &project}, module.Actor{User: me}).
			Return(module.Feed{}, "", module.ErrNotInPlan).Once()
		_, err := r.HandlePostProjectFeed(t.Context(), calendars.ProjectFeedInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Project: project,
		})
		assert.Equal(t, resterrors.PlanLimit, restType(t, err))
	})

	t.Run("revoking a feed one does not have", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().DeleteFeed(mock.Anything, ws, module.FeedTarget{Calendar: &cal}, module.Actor{User: me}).
			Return(module.ErrNoSuchFeed).Once()
		_, err := r.HandleDeleteFeed(t.Context(), calendars.CalendarInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: cal,
		})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}
