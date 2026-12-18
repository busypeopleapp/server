package chats_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Backgrounds(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	bg := module.Background{ID: id, Name: "beach.jpg", MimeType: "image/jpeg", Size: 10, Owner: me, Shared: true,
		CreatedAt: time.Now()}

	t.Run("lists what the caller sees", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Backgrounds(mock.Anything, ws, module.Actor{User: me}).Return([]module.Background{bg}, nil).Once()
		resp, err := r.HandleGetBackgrounds(t.Context(), chats.GetBackgroundsInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false),
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.BackgroundsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, id, out.List[0].ID)
		assert.True(t, out.List[0].Shared)
	})

	t.Run("adds one", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().AddBackground(mock.Anything, ws, id, true, module.Actor{User: me}).Return(bg, nil).Once()
		resp, err := r.HandlePostBackground(t.Context(), chats.PostBackgroundInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), File: id, Shared: true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("a workspace admin stops sharing one and deletes it", func(t *testing.T) {
		r, m := getInstance(t)
		admin := module.Actor{User: me, WorkspaceAdmin: true}
		m.EXPECT().SetBackgroundShared(mock.Anything, ws, id, false, admin).Return(bg, nil).Once()
		_, err := r.HandlePatchBackground(t.Context(), chats.PatchBackgroundInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), ID: id, Shared: new(false),
		})
		require.NoError(t, err)

		m.EXPECT().DeleteBackground(mock.Anything, ws, id, admin).Return(nil).Once()
		_, err = r.HandleDeleteBackground(t.Context(), chats.BackgroundInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), ID: id,
		})
		require.NoError(t, err)
	})

	t.Run("background errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrBackgroundsDisabled, resterrors.Forbidden},
			{module.ErrNoSuchBackground, resterrors.NotFound},
			{module.ErrInvalidBackground, resterrors.InvalidRequest},
			{module.ErrTooManyBackgrounds, resterrors.Conflict},
			{module.ErrTooManySharedBackgrounds, resterrors.Conflict},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().
				AddBackground(mock.Anything, ws, id, false, mock.Anything).
				Return(module.Background{}, c.err).
				Once()
			_, err := r.HandlePostBackground(t.Context(), chats.PostBackgroundInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), File: id,
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})
}
