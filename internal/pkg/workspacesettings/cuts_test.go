package workspacesettings_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Cuts(t *testing.T) {
	ws := types.NewIDV7Random()
	stored := func() *pgxmock.Rows {
		return pgxmock.NewRows(settingColumns).
			AddRow(ws, string(plannedKey), "40", time.Now(), types.NullIDV7{})
	}

	t.Run("a feature left out turns its setting off, a lower limit lowers its setting", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(t, m, stored())
		expectCap(m, 50)
		cuts, err := i.Cuts(t.Context(), ws, plans.NewEntitlements(nil),
			plans.NewEntitlements(testPlan(nil, map[plans.LimitKey]int64{planLimit: 20})))
		require.NoError(t, err)
		assert.Equal(t, []workspacesettings.Cut{
			{Key: gatedKey, Kind: workspacesettings.KindBool, Title: "Gated", Before: "true", After: "false",
				Feature: planFeature},
			{Key: plannedKey, Kind: workspacesettings.KindInt, Title: "Planned", Before: "40", After: "20",
				Limit: planLimit, Customized: true},
		}, cuts)
	})

	t.Run("a more generous plan cuts nothing, nor does a limit above the value", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(t, m, stored())
		expectCap(m, 50)
		cuts, err := i.Cuts(t.Context(), ws,
			plans.NewEntitlements(testPlan(nil, nil)),
			plans.NewEntitlements(testPlan([]plans.Feature{planFeature}, map[plans.LimitKey]int64{planLimit: 45})))
		require.NoError(t, err)
		assert.Empty(t, cuts)
	})
}

func TestInstance_PlanChangeHandlers(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	planned := messages.Entitlements{Planned: true}

	// expectReport expects the cut of `gatedKey` logged and published.
	expectReport := func(t *testing.T, m *mocks) {
		t.Helper()
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		expectCap(m, 50)
		m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.SubjectID == ws.String() && p.Admin == nil && p.Metadata["setting"] == string(gatedKey) &&
				p.Metadata["value"] == "false" && p.Metadata["reason"] == "plan"
		}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectQuery("-- name: SelectWorkspaceAdmins").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(admin))
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.WorkspaceSettingsCut) bool {
				return msg.WorkspaceID == ws && len(msg.Admins) == 1 && msg.Admins[0] == admin &&
					len(msg.Settings) == 1 && msg.Settings[0].Key == string(gatedKey)
			}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
	}
	// begin opens the transaction handlers run in.
	begin := func(t *testing.T, m *mocks) pgx.Tx {
		t.Helper()
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		return tx
	}
	envelope := func(t *testing.T, msg messages.Message) *messages.Envelope {
		t.Helper()
		data, err := json.Marshal(msg)
		require.NoError(t, err)
		return &messages.Envelope{Type: msg.GetType(), Data: data}
	}

	t.Run("a workspace given a plan without a feature has its settings reported", func(t *testing.T) {
		i, m := getInstance(t)
		tx := begin(t, m)
		expectReport(t, m)
		require.NoError(t, i.HandleWorkspacePlanChanged(t.Context(), tx, envelope(t,
			messages.NewWorkspacePlanChanged(ws, messages.Entitlements{}, planned))))
	})

	t.Run("a plan losing a feature has the settings of its workspaces reported", func(t *testing.T) {
		i, m := getInstance(t)
		plan := types.NewIDV7Random()
		tx := begin(t, m)
		m.write.ExpectQuery("-- name: SelectWorkspacesByPlan").WithArgs(plan).
			WillReturnRows(pgxmock.NewRows([]string{"workspace"}).AddRow(ws))
		expectReport(t, m)
		require.NoError(t, i.HandlePlanUpdated(t.Context(), tx, envelope(t, messages.NewPlanUpdated(plan,
			messages.Entitlements{Planned: true, Features: []string{string(planFeature)}}, planned))))
	})

	t.Run("nothing cut, nothing reported", func(t *testing.T) {
		i, m := getInstance(t)
		expectRows(t, m, pgxmock.NewRows(settingColumns))
		expectCap(m, 50)
		require.NoError(t, i.HandleWorkspacePlanChanged(t.Context(), nil, envelope(t,
			messages.NewWorkspacePlanChanged(ws, planned, messages.Entitlements{}))))
	})
}
