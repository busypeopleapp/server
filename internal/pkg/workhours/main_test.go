package workhours_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cacheMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	whMocks "busypeople.tech/server/testhelpers/mocks/internals/workhours"
)

type mocks struct {
	adminLogs         *whMocks.AdminLogs
	store             *cacheMocks.Storer
	workspaces        *whMocks.Workspaces
	workspaceSettings *whMocks.WorkspaceSettings
	read              pgxmock.PgxConnIface
	write             pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*workhours.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs:         whMocks.NewAdminLogs(t),
		store:             cacheMocks.NewStorer(t),
		workspaces:        whMocks.NewWorkspaces(t),
		workspaceSettings: whMocks.NewWorkspaceSettings(t),
		read:              read,
		write:             write,
	}
	return workhours.New(m.workspaceSettings, m.workspaces, m.adminLogs, dbDriver, m.store, zap.NewNop()), m
}

// restricts reads a feature's restriction setting as on or off.
func restricts(m *mocks, ws types.IDV7, key workspacesettings.Key, on bool) {
	m.workspaceSettings.On("Bool", mock.Anything, ws, key).Return(on, nil).Once()
}

// timeZone reads the workspace's time zone.
func timeZone(m *mocks, ws types.IDV7, tz string) {
	m.workspaceSettings.On("String", mock.Anything, ws, workhours.WorkspaceTimeZone).Return(tz, nil).Once()
}

// expectStored makes the cache load a workspace's schedule (nil: none
// set, the default) and exempt members from the read connection.
func expectStored(
	t testing.TB,
	m *mocks,
	ws types.IDV7,
	ranges map[time.Weekday][]workhours.Range,
	exempt ...types.IDV7,
) {
	t.Helper()
	m.read.ExpectQuery("-- name: HasWorkHours").WithArgs(ws).
		WillReturnRows(m.read.NewRows([]string{"exists"}).AddRow(ranges != nil))
	if ranges != nil {
		rows := m.read.NewRows([]string{"workspace", "day", "starts_at", "ends_at"})
		for day := range 7 {
			for _, r := range ranges[time.Weekday(day)] {
				iso := int16(day)
				if iso == 0 {
					iso = 7
				}
				rows.AddRow(ws, iso, db.FromClock(time.Duration(r.Start)*time.Minute),
					db.FromClock(time.Duration(r.End)*time.Minute))
			}
		}
		m.read.ExpectQuery("-- name: SelectWorkHoursRanges").WithArgs(ws).WillReturnRows(rows)
	}
	rows := m.read.NewRows([]string{"user"})
	for _, u := range exempt {
		rows.AddRow(u)
	}
	m.read.ExpectQuery("-- name: SelectWorkHoursExempt").WithArgs(ws).WillReturnRows(rows)
	m.store.On("Once", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		data, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(data, args.Get(2)))
	}).Once()
}
