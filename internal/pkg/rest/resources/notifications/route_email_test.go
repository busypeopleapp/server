package notifications_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/rest/resources/notifications"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_EmailPrefs(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("reads the defaults", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("GetEmailPrefs", mock.Anything, ws, user).Return(module.DefaultEmailPrefs, nil).Once()
		in := notifications.EmailPrefsInput{WorkspaceID: ws}
		in.Session.User = user

		resp, err := r.HandleGetEmailPrefs(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, notifications.EmailPrefsOutput{Mode: "daily", DailyTime: "08:00", BatchedPerDay: 4},
			resp.Response)
	})

	t.Run("not offered while the instance sends no emails", func(t *testing.T) {
		r := getInstanceWithoutMailing(t)
		in := notifications.EmailPrefsInput{WorkspaceID: ws}
		in.Session.User = user

		_, err := r.HandleGetEmailPrefs(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NoMailing, restErr.Type)
	})

	t.Run("a time not as HH:MM is refused on daily_time", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("SetEmailPrefs", mock.Anything, ws, user, module.EmailPrefs{
			Mode: repository.NotificationEmailModeDaily, DailyTime: "8h", BatchedPerDay: 4,
		}).Return(module.EmailPrefs{}, module.ErrInvalidEmailPrefs).Once()
		in := notifications.PutEmailPrefsInput{Mode: "daily", DailyTime: "8h", BatchedPerDay: 4, WorkspaceID: ws}
		in.Session.User = user

		_, err := r.HandlePutEmailPrefs(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "daily_time")
	})
}
