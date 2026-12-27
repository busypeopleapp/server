package workspaces_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// readMembers reads members through each route open to integrations.
func readMembers(
	ctx context.Context,
	t *testing.T,
	r *workspaces.Resources,
	m *mocks,
	members ...wsPkg.WorkspaceMember,
) map[string][]workspaces.WorkspaceMemberOutput {
	t.Helper()
	wsID := types.NewIDV7Random()
	out := map[string][]workspaces.WorkspaceMemberOutput{}

	m.ws.EXPECT().GetMembers(mock.Anything, wsID, mock.Anything).Return(members, nil).Once()
	resp, err := r.HandleGetMembersBatch(ctx, workspaces.GetMembersBatchInput{WorkspaceID: wsID})
	require.NoError(t, err)
	batch, ok := resp.Response.(workspaces.WorkspaceMembersOutput)
	require.True(t, ok)
	out["batch"] = batch.List

	m.ws.EXPECT().SearchMembers(mock.Anything, mock.Anything).Return(members, int64(len(members)), nil).Once()
	resp, err = r.HandleGetMembers(ctx, workspaces.GetMembersInput{WorkspaceID: wsID})
	require.NoError(t, err)
	list, ok := resp.Response.(workspaces.WorkspaceMembersOutput)
	require.True(t, ok)
	out["search"] = list.List

	for _, member := range members {
		m.ws.EXPECT().GetMember(mock.Anything, wsID, member.UserID).Return(member, nil).Once()
		resp, err = r.HandleGetMember(ctx, workspaces.GetMemberInput{WorkspaceID: wsID, UserID: member.UserID})
		require.NoError(t, err)
		one, isMember := resp.Response.(workspaces.WorkspaceMemberOutput)
		require.True(t, isMember)
		out["single"] = append(out["single"], one)
	}
	return out
}

func Test_Resource_MemberLocaleAndTimeZone(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	set := wsPkg.WorkspaceMember{UserID: types.NewIDV7Random(), Locale: "fr_FR", TimeZone: new("Europe/Paris")}
	unset := wsPkg.WorkspaceMember{UserID: types.NewIDV7Random()}
	asIntegration := integrations.WithAccess(t.Context(), integrations.Access{})

	t.Run("an integration gets theirs, else the workspace's", func(t *testing.T) {
		for workspaceLocale, want := range map[string]string{
			"fr_FR": "fr_FR", "en_US": "en_US", "xx_XX": "en_US",
		} {
			r, m := getInstance(t)
			m.locale = workspaceLocale
			tokyo, loadErr := time.LoadLocation("Asia/Tokyo")
			require.NoError(t, loadErr)
			m.workHours.EXPECT().Location(mock.Anything, mock.Anything, set.TimeZone).Return(paris, nil)
			m.workHours.EXPECT().Location(mock.Anything, mock.Anything, (*string)(nil)).Return(tokyo, nil)

			for route, got := range readMembers(asIntegration, t, r, m, set, unset) {
				require.Len(t, got, 2, route)
				assert.Equal(t, "fr_FR", got[0].EffectiveLocale, route)
				assert.Equal(t, "Europe/Paris", got[0].EffectiveTimeZone, route)
				assert.Equal(t, want, got[1].EffectiveLocale, route)
				assert.Equal(t, "Asia/Tokyo", got[1].EffectiveTimeZone, route)
				assert.Nil(t, got[1].TimeZone, route)
			}
		}
	})

	t.Run("a person's session does not", func(t *testing.T) {
		r, m := getInstance(t)
		for route, got := range readMembers(t.Context(), t, r, m, set, unset) {
			for _, member := range got {
				assert.Empty(t, member.EffectiveLocale, route)
				assert.Empty(t, member.EffectiveTimeZone, route)
			}
		}
	})

	t.Run("errors bubble", func(t *testing.T) {
		broken := errors.New("broken")
		wsID := types.NewIDV7Random()
		read := func(r *workspaces.Resources, m *mocks) error {
			m.ws.EXPECT().GetMember(mock.Anything, wsID, unset.UserID).Return(unset, nil).Once()
			_, readErr := r.HandleGetMember(
				asIntegration,
				workspaces.GetMemberInput{WorkspaceID: wsID, UserID: unset.UserID},
			)
			return readErr
		}
		r, m := getInstance(t)
		m.localeErr = broken
		require.ErrorIs(t, read(r, m), broken)

		r, m = getInstance(t)
		m.workHours.EXPECT().Location(mock.Anything, mock.Anything, mock.Anything).Return(nil, broken).Once()
		require.ErrorIs(t, read(r, m), broken)
	})
}
