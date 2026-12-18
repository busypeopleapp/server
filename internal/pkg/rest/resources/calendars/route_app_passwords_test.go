package calendars_test

import (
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

func Test_Resource_AppPasswords(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a new password comes once, with what to sign in with", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().CreateAppPassword(mock.Anything, ws, "iPhone", module.Actor{User: me}).
			Return(module.AppPassword{ID: types.NewIDV7Random(), Name: "iPhone", CreatedAt: time.Now()}, "pw", nil).
			Once()
		resp, err := r.HandlePostAppPassword(t.Context(), calendars.PostAppPasswordInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Name: "iPhone",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(calendars.AppPasswordOutput)
		require.True(t, ok)
		require.NotNil(t, out.Password)
		assert.Equal(t, "pw", *out.Password)
		assert.Equal(t, "foo@bar.com", *out.Username)
		assert.Equal(t, "https://api.example.com/dav/", *out.ServerURL)

		m.EXPECT().AppPasswords(mock.Anything, ws, module.Actor{User: me}).
			Return([]module.AppPassword{{Name: "iPhone"}}, nil).Once()
		resp, err = r.HandleGetAppPasswords(t.Context(), calendars.AppPasswordsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false),
		})
		require.NoError(t, err)
		list, ok := resp.Response.(calendars.AppPasswordsOutput)
		require.True(t, ok)
		require.Len(t, list.List, 1)
		assert.Nil(t, list.List[0].Password, "the password is not kept")
	})

	t.Run("errors", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().CreateAppPassword(mock.Anything, ws, "x", mock.Anything).
			Return(module.AppPassword{}, "", module.ErrTooManyAppPasswords).Once()
		_, err := r.HandlePostAppPassword(t.Context(), calendars.PostAppPasswordInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Name: "x",
		})
		assert.Equal(t, resterrors.Conflict, restType(t, err))

		m.EXPECT().CreateAppPassword(mock.Anything, ws, "x", mock.Anything).
			Return(module.AppPassword{}, "", module.ErrNotInPlan).Once()
		_, err = r.HandlePostAppPassword(t.Context(), calendars.PostAppPasswordInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Name: "x",
		})
		assert.Equal(t, resterrors.PlanLimit, restType(t, err))

		m.EXPECT().CreateAppPassword(mock.Anything, ws, "x", mock.Anything).
			Return(module.AppPassword{}, "", module.ErrSyncDisabled).Once()
		_, err = r.HandlePostAppPassword(t.Context(), calendars.PostAppPasswordInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Name: "x",
		})
		assert.Equal(t, resterrors.Forbidden, restType(t, err))

		id := types.NewIDV7Random()
		m.EXPECT().DeleteAppPassword(mock.Anything, ws, id, mock.Anything).Return(module.ErrNoSuchAppPassword).Once()
		_, err = r.HandleDeleteAppPassword(t.Context(), calendars.AppPasswordInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
		})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}
