package workspacesettings_test

import (
	"context"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/testhelpers"
	cacheMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspacesettings"
)

const (
	limitKey   workspacesettings.Key = "test.limit"
	flagKey    workspacesettings.Key = "test.flag"
	gatedKey   workspacesettings.Key = "test.gated"
	plannedKey workspacesettings.Key = "test.planned"
	steppedKey workspacesettings.Key = "test.stepped"
	cappedKey  workspacesettings.Key = "test.capped"
	keptKey    workspacesettings.Key = "test.kept"

	planFeature plans.Feature  = "test_ws_feature"
	planLimit   plans.LimitKey = "test_ws_limit"

	capCategory settings.Key = "test"
	capKey      settings.Key = "test.limit_cap"
	flagCapKey  settings.Key = "test.capped_on"
)

func init() {
	if err := workspacesettings.RegisterCategory(
		workspacesettings.CategoryInfo{Key: "test", Title: "Test"},
	); err != nil {
		panic(err)
	}
	if err := plans.RegisterFeature(plans.FeatureInfo{Key: planFeature, Title: "Feature"}); err != nil {
		panic(err)
	}
	if err := plans.RegisterLimit(plans.LimitInfo{Key: planLimit, Title: "Limit"}); err != nil {
		panic(err)
	}
	if err := workspacesettings.Register(
		workspacesettings.RegisterParams{
			Key: limitKey, Default: int64(10), Min: 1,
			CapCategory: capCategory, CapKey: capKey, Title: "Limit",
		},
		workspacesettings.RegisterParams{Key: flagKey, Default: true, Title: "Flag"},
		workspacesettings.RegisterParams{Key: gatedKey, Default: true, Title: "Gated", Feature: planFeature},
		workspacesettings.RegisterParams{
			Key: plannedKey, Default: int64(10), Min: 1,
			CapCategory: capCategory, CapKey: capKey, Title: "Planned", PlanLimit: planLimit,
		},
		workspacesettings.RegisterParams{
			Key: steppedKey, Default: int64(30), Min: 5, Max: 1440, Step: 5, Title: "Stepped",
		},
		workspacesettings.RegisterParams{
			Key: cappedKey, Default: true, CapCategory: capCategory, CapKey: flagCapKey, Title: "Capped",
		},
		workspacesettings.RegisterParams{Key: keptKey, Default: true, KeepDefault: true, Title: "Kept"},
	); err != nil {
		panic(err)
	}
}

var settingColumns = []string{"workspace", "key", "value", "updated_at", "updated_by"}

type mocks struct {
	// flagCapOff turns off the instance setting capping cappedKey.
	flagCapOff bool

	adminLogs *wsMocks.AdminLogs
	broker    *wsMocks.Broker
	plans     *wsMocks.Plans
	read      pgxmock.PgxConnIface
	settings  *wsMocks.Settings
	store     *cacheMocks.Storer
	write     pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*workspacesettings.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs: wsMocks.NewAdminLogs(t),
		broker:    wsMocks.NewBroker(t),
		plans:     wsMocks.NewPlans(t),
		read:      read,
		settings:  wsMocks.NewSettings(t),
		store:     cacheMocks.NewStorer(t),
		write:     write,
	}
	// Settings other packages register are listed too: the second
	// factor's trust days and the integrations switch read their instance
	// cap.
	m.settings.On("GetInt64", mock.Anything, settings.Key("auth"), settings.Key("mfa_trust_days_max")).
		Return(int64(30), nil).Maybe()
	m.settings.On("GetBool", mock.Anything, settings.Key("integrations"), settings.Key("integrations.enabled")).
		Return(true, nil).Maybe()
	m.settings.EXPECT().GetBool(mock.Anything, capCategory, flagCapKey).
		RunAndReturn(func(context.Context, settings.Key, settings.Key, ...bool) (bool, error) { return !m.flagCapOff, nil }).
		Maybe()
	return workspacesettings.New(m.adminLogs, m.broker, m.settings, m.plans, dbDriver, m.store, zap.NewNop()), m
}

// expectRows makes the cache load the stored settings from the read
// connection, returning `rows`.
func expectRows(t testing.TB, m *mocks, rows *pgxmock.Rows) {
	t.Helper()
	m.read.ExpectQuery("-- name: SelectWorkspaceSettings").WithArgs(pgxmock.AnyArg()).WillReturnRows(rows)
	m.store.On("Once", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		got, ok := v.([]*repository.WorkspacesSetting)
		require.True(t, ok)
		dest, ok := args.Get(2).(*[]*repository.WorkspacesSetting)
		require.True(t, ok)
		*dest = got
	}).Once()
}

func expectCap(m *mocks, value int64) {
	m.settings.On("GetInt64", mock.Anything, capCategory, capKey).Return(value, nil)
}

// expectPlan makes the workspace's plan the given one (nil: no plan),
// whenever it is read.
func expectPlan(m *mocks, plan *plans.Plan) {
	m.plans.On("Entitlements", mock.Anything, mock.Anything).Return(plans.NewEntitlements(plan), nil).Maybe()
}

// testPlan is a plan including `features`, with `limits` on settings.
func testPlan(features []plans.Feature, limits map[plans.LimitKey]int64) *plans.Plan {
	return plans.NewPlan(&repository.Plan{Name: "test"}, features, limits)
}
