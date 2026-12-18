package chats_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func restType(t *testing.T, err error) resterrors.ErrorType {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "not a REST error: %v", err)
	return restErr.Type
}

func Test_Resource_HandlePostChat(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a channel defaults to public and passes the workspace admin flag", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.EXPECT().CreateChannel(mock.Anything, mock.MatchedBy(func(p module.CreateChannelParams) bool {
			return p.Visibility == repository.ChatVisibilityPublic && p.Name == "general" &&
				p.Actor.User == me && p.Actor.WorkspaceAdmin
		})).Return(module.ChatWithMember{ID: id, Kind: repository.ChatKindChannel, CreatedAt: time.Now()}, nil).Once()

		resp, err := r.HandlePostChat(t.Context(), chats.PostChatInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), Kind: "channel", Name: "general",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(chats.ChatOutput)
		require.True(t, ok)
		assert.Equal(t, id, out.ID)
	})

	t.Run("domain errors map to REST errors", func(t *testing.T) {
		cases := []struct {
			err error
			typ resterrors.ErrorType
		}{
			{module.ErrForbidden, resterrors.Forbidden},
			{module.ErrNameUsed, resterrors.Conflict},
			{module.ErrGroupSize, resterrors.InvalidRequest},
			{module.ErrNotWorkspaceMember, resterrors.InvalidRequest},
		}
		for _, c := range cases {
			r, m := getInstance(t)
			m.EXPECT().CreateGroup(mock.Anything, mock.Anything).Return(module.ChatWithMember{}, c.err).Once()
			_, err := r.HandlePostChat(t.Context(), chats.PostChatInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Kind: "group",
			})
			assert.Equal(t, c.typ, restType(t, err), c.err.Error())
		}
	})
}

func Test_Resource_HandleGetChat(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().
		Get(mock.Anything, ws, id, module.Actor{User: me}).
		Return(module.ChatWithMember{}, module.ErrNoSuchChat).
		Once()

	_, err := r.HandleGetChat(
		t.Context(),
		chats.GetChatInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id},
	)
	assert.Equal(t, resterrors.NotFound, restType(t, err))
}

func Test_Resource_HandlePatchMember(t *testing.T) {
	ws, me, id, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().SetRole(mock.Anything, ws, id, other, repository.ChatMemberRoleAdmin, module.Actor{User: me}).
		Return(module.Member{User: other, Role: repository.ChatMemberRoleAdmin, Notify: repository.ChatNotifyAll}, nil).
		Once()

	resp, err := r.HandlePatchMember(t.Context(), chats.PatchMemberInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, UserID: other, Role: "admin",
	})
	require.NoError(t, err)
	out, ok := resp.Response.(chats.MemberOutput)
	require.True(t, ok)
	assert.Equal(t, "admin", out.Role)
}

func Test_Resource_HandlePostLeave(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().Leave(mock.Anything, ws, id, module.Actor{User: me}).Return(module.ErrLastAdmin).Once()

	_, err := r.HandlePostLeave(
		t.Context(),
		chats.ChatActionInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id},
	)
	assert.Equal(t, resterrors.Conflict, restType(t, err))
}

func Test_Resource_HandleGetBans(t *testing.T) {
	ws, me, id, banned := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("lists the bans", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().ListBans(mock.Anything, ws, id, module.Actor{User: me}, mock.Anything, mock.Anything).
			Return([]module.Ban{{User: banned, BannedBy: &me, CreatedAt: time.Now()}}, int64(1), nil).Once()

		resp, err := r.HandleGetBans(t.Context(), chats.GetBansInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.BansOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, banned, out.List[0].User)
		assert.Equal(t, &me, out.List[0].BannedBy)
	})

	t.Run("only those who can ban", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().ListBans(mock.Anything, ws, id, module.Actor{User: me}, mock.Anything, mock.Anything).
			Return(nil, 0, module.ErrForbidden).Once()

		_, err := r.HandleGetBans(t.Context(), chats.GetBansInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
		})
		assert.Equal(t, resterrors.Forbidden, restType(t, err))
	})
}

func Test_Resource_HandlePatchPrefs_Mute(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().
		UpdatePrefs(mock.Anything, ws, id, module.Actor{User: me}, mock.MatchedBy(func(p module.PrefsParams) bool {
			return p.Muted != nil && *p.Muted && p.MutedUntil == nil
		})).
		Return(module.Member{User: me, Muted: true, JoinedAt: time.Now()}, nil).
		Once()

	resp, err := r.HandlePatchPrefs(t.Context(), chats.PatchPrefsInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id, Muted: new(true),
	})
	require.NoError(t, err)
	out, ok := resp.Response.(chats.MemberOutput)
	require.True(t, ok)
	assert.True(t, out.Muted)
	assert.Nil(t, out.MutedUntil)
}
