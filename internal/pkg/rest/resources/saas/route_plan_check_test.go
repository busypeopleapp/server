package saas_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

func Test_Resources_HandleCheckPlan(t *testing.T) {
	in := saas.PlanCheckInput{ExternalID: "acme", Plan: "pro"}

	t.Run("excesses and settings", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("CheckPlan", mock.Anything, "acme", "pro").Return(saasPkg.PlanCheck{
			Excesses: []saasPkg.Excess{{Kind: saasPkg.ExcessQuota, Key: "users", Used: 12, Allowed: 10}},
			Settings: []workspacesettings.Cut{
				{Key: "calendars.sync", Before: "true", After: "false", Feature: "calendars_sync"},
				{Key: "chats.group.max_members", Before: "50", After: "20", Limit: "group_members", Customized: true},
			},
		}, nil).Once()
		resp, err := r.HandleCheckPlan(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, saas.PlanCheckOutput{
			Excesses: []saas.ExcessOutput{{Kind: "quota", Key: "users", Used: 12, Allowed: 10}},
			Settings: []saas.SettingCutOutput{
				{Key: "calendars.sync", Feature: new("calendars_sync"), Before: "true", After: "false"},
				{
					Key: "chats.group.max_members", Limit: new("group_members"),
					Before: "50", After: "20", Customized: true,
				},
			},
		}, resp.Response)
	})

	t.Run("a workspace that fits has empty lists, not null ones", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("CheckPlan", mock.Anything, "acme", "pro").Return(saasPkg.PlanCheck{}, nil).Once()
		resp, err := r.HandleCheckPlan(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, saas.PlanCheckOutput{
			Excesses: []saas.ExcessOutput{}, Settings: []saas.SettingCutOutput{},
		}, resp.Response)
	})

	for want, err := range map[resterrors.ErrorType]error{
		resterrors.NotFound:       workspaces.ErrNoSuchWorkspace,
		resterrors.InvalidRequest: saasPkg.ErrUnknownPlan,
	} {
		t.Run(string(want), func(t *testing.T) {
			r, m := getInstance(t)
			m.saas.On("CheckPlan", mock.Anything, "acme", "pro").Return(saasPkg.PlanCheck{}, err).Once()
			_, handleErr := r.HandleCheckPlan(t.Context(), in)
			var restErr *resterrors.Error
			require.ErrorAs(t, handleErr, &restErr)
			assert.Equal(t, want, restErr.Type)
		})
	}
}
