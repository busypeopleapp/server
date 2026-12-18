package groups_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	groupsMocks "busypeople.tech/server/testhelpers/mocks/internals/groups"
)

type mocks struct {
	adminLogs  *groupsMocks.AdminLogs
	workspaces *groupsMocks.Workspaces
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*groups.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs:  groupsMocks.NewAdminLogs(t),
		workspaces: groupsMocks.NewWorkspaces(t),
		read:       read,
		write:      write,
	}
	return groups.New(m.workspaces, m.adminLogs, dbDriver, zap.NewNop()), m
}

var groupColumns = []string{"id", "workspace", "name", "description", "created_by", "created_at", "updated_at"}

// groupRow is a group row, for RETURNING * queries.
func groupRow(id, ws types.IDV7, name string) *pgxmock.Rows {
	now := time.Now()
	return pgxmock.NewRows(groupColumns).AddRow(id, ws, name, pgtype.Text{}, types.NullIDV7{}, now, now)
}

// expectGet stages a group read, with its members count.
func expectGet(q pgxmock.PgxConnIface, id, ws types.IDV7, members int64) {
	now := time.Now()
	q.ExpectQuery("-- name: SelectGroup :one").WithArgs(id, ws).
		WillReturnRows(pgxmock.NewRows(append(append([]string{}, groupColumns...), "members_count")).
			AddRow(id, ws, "Design", pgtype.Text{}, types.NullIDV7{}, now, now, members))
}

// expectLog stages an admin log entry on a group.
func expectLog(m *mocks, id types.IDV7) {
	m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
		return p.SubjectID == id.String()
	}), mock.Anything).Return(&adminlogs.AdminLog{}, nil).Once()
}
