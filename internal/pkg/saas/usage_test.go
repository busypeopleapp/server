package saas_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Usage(t *testing.T) {
	i, m := getInstance(t)
	wsID := types.NewIDV7Random()
	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	m.read.ExpectQuery("-- name: SelectSaaSWorkspacesUsage").
		WithArgs(pgxmock.AnyArg(), month, types.NullIDV7{}).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "external_id", "state", "plan_external_id",
			"seats", "storage_bytes", "messages", "projects", "documents", "call_seconds",
		}).
			AddRow(wsID, "acme", "read_only", db.FromString("pro"), int64(3), int64(2048), int64(40), int64(2), int64(7), int64(5400)).
			AddRow(types.NewIDV7Random(), "solo", "active", pgtype.Text{}, int64(1), int64(0), int64(0), int64(0), int64(0), int64(0)),
		)
	m.read.ExpectQuery("-- name: SelectSaaSInstanceUsage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), month).
		WillReturnRows(pgxmock.NewRows([]string{
			"storage_bytes", "users", "active_users", "call_seconds",
			"workspaces_active", "workspaces_read_only", "workspaces_locked", "workspaces_deleted",
		}).AddRow(int64(4096), int64(12), int64(9), int64(7200), int64(4), int64(1), int64(0), int64(2)))

	u, err := i.Usage(t.Context())
	require.NoError(t, err)
	assert.Equal(t, month, u.Month)
	require.Len(t, u.Workspaces, 2)
	acme := u.Workspaces[0]
	assert.Equal(t, "acme", acme.ExternalID)
	assert.Equal(t, wsID, acme.Workspace)
	assert.Equal(t, repository.WorkspaceStateReadOnly, acme.State)
	assert.Equal(t, new("pro"), acme.Plan)
	assert.Equal(t, int64(3), acme.Seats)
	assert.Equal(t, 90*time.Minute, acme.CallTime)
	assert.Nil(t, u.Workspaces[1].Plan)
	assert.Equal(t, int64(9), u.Instance.ActiveUsers)
	assert.Equal(t, 2*time.Hour, u.Instance.CallTime)
	assert.Equal(t, int64(1), u.Instance.Workspaces[repository.WorkspaceStateReadOnly])
	assert.Equal(t, int64(2), u.Instance.Deleted)
}
