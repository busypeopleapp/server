package integrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspacesettings"
)

// getWorkspaceSettings returns the workspace settings of a workspace that
// turned integrations on, on an instance that has them on or off.
func getWorkspaceSettings(t testing.TB, ws types.IDV7, instanceOn bool) *workspacesettings.Instance {
	t.Helper()
	handler, _, _ := testhelpers.GetTestDB(t)
	instance, plan, store := wsMocks.NewSettings(t), wsMocks.NewPlans(t), cachestoreMocks.NewStorer(t)
	instance.EXPECT().GetBool(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, category, key settings.Key, _ ...bool) (bool, error) {
			if category == integrations.SettingsCategory && key == integrations.SettingsEnabled {
				return instanceOn, nil
			}
			return true, nil
		}).Maybe()
	// The caps of the settings other packages register.
	instance.On("GetInt64", mock.Anything, mock.Anything, mock.Anything).Return(int64(30), nil).Maybe()
	plan.On("Entitlements", mock.Anything, ws).Return(plans.NewEntitlements(nil), nil).Maybe()
	store.On("Once", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			dest, ok := args.Get(2).(*[]*repository.WorkspacesSetting)
			require.True(t, ok)
			*dest = []*repository.WorkspacesSetting{
				{Workspace: ws, Key: string(integrations.WorkspaceEnabled), Value: "true", UpdatedAt: time.Now()},
			}
		}).Return(nil).Maybe()
	return workspacesettings.New(
		wsMocks.NewAdminLogs(t), wsMocks.NewBroker(t), instance, plan, handler, store, zap.NewNop(),
	)
}

func Test_WorkspaceEnabled_FollowsInstance(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	listed := func(t *testing.T, i *workspacesettings.Instance) workspacesettings.Setting {
		t.Helper()
		list, err := i.List(t.Context(), ws)
		require.NoError(t, err)
		for _, s := range list {
			if s.Key == integrations.WorkspaceEnabled {
				return s
			}
		}
		require.Fail(t, "the setting is not listed")
		return workspacesettings.Setting{}
	}

	t.Run("off on the instance: unavailable, and refused", func(t *testing.T) {
		i := getWorkspaceSettings(t, ws, false)
		s := listed(t, i)
		assert.False(t, s.Available)
		assert.Equal(t, workspacesettings.UnavailableInstance, s.UnavailableReason)
		assert.Equal(t, "false", s.Value)
		assert.True(t, s.Customized, "the workspace's choice is kept")

		on, err := i.Bool(t.Context(), ws, integrations.WorkspaceEnabled)
		require.NoError(t, err)
		assert.False(t, on)

		_, err = i.Set(t.Context(), ws,
			[]workspacesettings.Change{{Key: integrations.WorkspaceEnabled, Value: new("true")}}, &admin)
		require.ErrorIs(t, err, workspacesettings.ErrOffOnInstance)
	})

	t.Run("on again on the instance: the workspace's choice comes back", func(t *testing.T) {
		i := getWorkspaceSettings(t, ws, true)
		s := listed(t, i)
		assert.True(t, s.Available)
		assert.Empty(t, s.UnavailableReason)
		assert.Equal(t, "true", s.Value)

		on, err := i.Bool(t.Context(), ws, integrations.WorkspaceEnabled)
		require.NoError(t, err)
		assert.True(t, on)
	})
}

// An admin turning integrations off is a choice, told from a setting nobody
// ever set.
func Test_WorkspaceEnabled_KeepsOff(t *testing.T) {
	ws := types.NewIDV7Random()
	got, err := getWorkspaceSettings(t, ws, true).Preview(t.Context(), ws, []workspacesettings.Change{
		{Key: integrations.WorkspaceEnabled, Value: new("false")}, {Key: integrations.WorkspaceEnabled},
	})
	require.NoError(t, err)
	assert.Equal(t, []workspacesettings.Change{
		{Key: integrations.WorkspaceEnabled, Value: new("false")}, {Key: integrations.WorkspaceEnabled},
	}, got)
}
