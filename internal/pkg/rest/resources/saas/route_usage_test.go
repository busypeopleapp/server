package saas_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/pkg/types"
)

func Test_Resources_HandleGetUsage(t *testing.T) {
	r, m := getInstance(t)
	id := types.NewIDV7Random()
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	m.saas.On("Usage", mock.Anything).Return(saasPkg.Usage{
		Month: month,
		Workspaces: []saasPkg.WorkspaceUsage{{
			ExternalID: "acme", Workspace: id, State: repository.WorkspaceStateActive, Plan: new("pro"),
			Seats: 3, StorageBytes: 2048, Messages: 40, Projects: 2, Documents: 7, CallTime: 90 * time.Minute,
		}},
		Instance: saasPkg.InstanceUsage{
			StorageBytes: 4096,
			Users:        12,
			ActiveUsers:  9,
			CallTime:     2 * time.Hour,
			Workspaces: map[repository.WorkspaceState]int64{
				repository.WorkspaceStateActive: 4,
				repository.WorkspaceStateLocked: 1,
			},
			Deleted: 2,
		},
	}, nil).Once()

	resp, err := r.HandleGetUsage(t.Context(), saas.UsageInput{})
	require.NoError(t, err)
	out, ok := resp.Response.(saas.UsageOutput)
	require.True(t, ok)
	assert.Equal(t, month, out.Month)
	assert.Equal(t, []saas.WorkspaceUsageOutput{{
		ExternalID: "acme", ID: id, State: "active", Plan: new("pro"),
		Seats: 3, StorageBytes: 2048, Messages: 40, Projects: 2, Documents: 7, CallSeconds: 5400,
	}}, out.Workspaces)
	assert.Equal(t, saas.InstanceUsageOutput{
		StorageBytes: 4096, Users: 12, ActiveUsers: 9, CallSeconds: 7200,
		Workspaces: saas.WorkspacesStateOutput{Active: 4, Locked: 1, Deleted: 2},
	}, out.Instance)
}
