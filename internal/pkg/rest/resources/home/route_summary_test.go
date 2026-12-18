package home_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/home"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Summary(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	tokyo, errLoc := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, errLoc)

	t.Run("each count from its domain, the day in the caller's time zone", func(t *testing.T) {
		r, m := getInstance(t)
		m.workHours.On("Location", mock.Anything, ws, mock.Anything).Return(tokyo, nil).Once()
		// The day: a Tokyo midnight, and the next.
		isMidnight := mock.MatchedBy(func(at time.Time) bool {
			local := at.In(tokyo)
			return local.Hour() == 0 && local.Minute() == 0 && at.Location() == tokyo
		})
		m.projects.On("MyDueTasks", mock.Anything, ws, me, isMidnight, isMidnight).
			Return(projects.DueTasks{Overdue: 2, DueToday: 3}, nil).Once()
		m.calendars.On("PendingInvitations", mock.Anything, ws, me, mock.Anything).Return(int64(4), nil).Once()
		m.chats.On("UnreadMentions", mock.Anything, ws, me).Return(int64(5), nil).Once()
		m.documents.On("Counts", mock.Anything, ws, documents.Viewer{User: me, Admin: true}, isMidnight).
			Return(documents.Counts{ReviewsDue: 6, InReview: 9, RemindersOverdue: 7}, nil).Once()
		m.notifications.On("UnreadCount", mock.Anything, ws, me).Return(int64(8), nil).Once()

		resp, err := r.HandleGetSummary(
			t.Context(),
			home.SummaryInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, true)},
		)
		require.NoError(t, err)
		assert.Equal(t, home.SummaryOutput{
			Invitations: 4, ReviewsDue: 6, TasksOverdue: 2, TasksDueToday: 3, Mentions: 5, RemindersDue: 7,
			NotificationsUnread: 8,
		}, resp.Response)
	})

	t.Run("a failing count fails the summary", func(t *testing.T) {
		r, m := getInstance(t)
		m.workHours.On("Location", mock.Anything, ws, mock.Anything).Return(time.UTC, nil).Once()
		m.projects.On("MyDueTasks", mock.Anything, ws, me, mock.Anything, mock.Anything).
			Return(projects.DueTasks{}, assert.AnError).Once()
		m.calendars.On("PendingInvitations", mock.Anything, ws, me, mock.Anything).Return(int64(0), nil).Maybe()
		m.chats.On("UnreadMentions", mock.Anything, ws, me).Return(int64(0), nil).Maybe()
		m.documents.On("Counts", mock.Anything, ws, mock.Anything, mock.Anything).
			Return(documents.Counts{}, nil).
			Maybe()
		m.notifications.On("UnreadCount", mock.Anything, ws, me).Return(int64(0), nil).Maybe()

		_, err := r.HandleGetSummary(
			t.Context(),
			home.SummaryInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false)},
		)
		require.ErrorIs(t, err, assert.AnError)
	})
}
