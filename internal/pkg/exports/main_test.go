package exports_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	exportsMock "busypeople.tech/server/testhelpers/mocks/internals/exports"
)

var testNow = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// exportColumns are the columns of a workspaces_exports row.
var exportColumns = []string{
	"id", "workspace", "workspace_name", "workspace_slug", "user", "requested_by", "status", "attempts",
	"storage", "path", "size_bytes", "requested_at", "ready_at", "expires_at",
}

type mocks struct {
	adminLogs     *exportsMock.AdminLogs
	documents     *exportsMock.Documents
	files         *exportsMock.Files
	mailing       *exportsMock.Mailing
	notifications *exportsMock.Notifications
	storage       *exportsMock.Storage
	users         *exportsMock.Users
	workspaces    *exportsMock.Workspaces
	read          pgxmock.PgxConnIface
	write         pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*exports.Instance, mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	m := mocks{
		adminLogs:     exportsMock.NewAdminLogs(t),
		documents:     exportsMock.NewDocuments(t),
		files:         exportsMock.NewFiles(t),
		mailing:       exportsMock.NewMailing(t),
		notifications: exportsMock.NewNotifications(t),
		storage:       exportsMock.NewStorage(t),
		users:         exportsMock.NewUsers(t),
		workspaces:    exportsMock.NewWorkspaces(t),
		read:          readMock,
		write:         writeMock,
	}
	return exports.New(m.adminLogs, m.documents, m.files, m.mailing, m.notifications, m.storage, m.users,
		m.workspaces, dbDriver, zap.NewNop()), m
}

// exportRow is a workspaces_exports row.
type exportRow struct {
	id, workspace, user, requestedBy types.IDV7
	status                           string
	attempts                         int16
	storage                          types.NullIDV7
	path                             *string
	size                             *int64
	readyAt, expiresAt               *time.Time
}

// exportRows returns the rows of exports.
func exportRows(rows ...exportRow) *pgxmock.Rows {
	out := pgxmock.NewRows(exportColumns)
	for _, r := range rows {
		out.AddRow(r.id, types.NewNullIDV7FromIDV7(&r.workspace), "Acme", "acme", r.user, r.requestedBy, r.status,
			r.attempts, r.storage, db.FromStringPTR(r.path), db.FromInt8PTR(r.size), testNow, db.FromTimePTR(r.readyAt),
			db.FromTimePTR(r.expiresAt))
	}
	return out
}

// claimRows is the row of a claimed export: where its previous attempt
// wrote, if any.
func claimRows(storageID *types.IDV7, path *string) *pgxmock.Rows {
	return pgxmock.NewRows([]string{"storage", "path"}).
		AddRow(types.NewNullIDV7FromIDV7(storageID), db.FromStringPTR(path))
}

// localDriver is a local storage driver under root.
func localDriver(t *testing.T, root string) storer.Driver {
	t.Helper()
	settings, err := json.Marshal(storer.LocalSettings{RootPath: root})
	require.NoError(t, err)
	drv, err := storer.NewLocal(t.Context(), storer.DriverConfig{Type: repository.StorageTypeLocal, Settings: settings})
	require.NoError(t, err)
	return drv
}
