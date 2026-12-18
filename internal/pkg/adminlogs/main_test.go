package adminlogs_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const testRetentionDays uint16 = 90

type mocks struct {
	read  pgxmock.PgxConnIface
	write pgxmock.PgxConnIface
}

// instanceAndMocks returns the concrete Instance (so internal helpers like
// cleanupOnce can be exercised) and the mocks struct.
func instanceAndMocks(t testing.TB) (*adminlogs.Instance, *mocks) {
	t.Helper()
	return instanceAndMocksWithRetention(t, testRetentionDays)
}

func instanceAndMocksWithRetention(t testing.TB, retentionDays uint16) (*adminlogs.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	i := adminlogs.New(adminlogs.Config{RetentionDays: retentionDays}, dbDriver, zap.NewNop())

	return i, &mocks{
		read:  readMock,
		write: writeMock,
	}
}

func getInstance(t testing.TB) (*adminlogs.Instance, *mocks) {
	t.Helper()
	i, m := instanceAndMocks(t)
	return i, m
}

var adminLogColumns = []string{
	"id", "admin", "created_at", "action", "subject_type", "subject_id",
	"metadata", "request_id", "ip_address",
}

var adminLogListColumns = append(append([]string{}, adminLogColumns...), "full_count")

func testDBAdminLog() *repository.AdminLog {
	id := types.NewIDV7Random()
	admin := types.NewIDV7Random()
	requestID := types.NewIDV7Random()
	ip := netip.MustParseAddr("203.0.113.7")
	return &repository.AdminLog{
		ID:          id,
		Admin:       types.NullIDV7{IDV7: admin, Valid: true},
		CreatedAt:   time.Date(2026, 4, 25, 10, 0, 0, 0, time.UTC),
		Action:      repository.AdminLogActionUpdate,
		SubjectType: repository.AdminLogSubjectTypeSetting,
		SubjectID:   "smtp_host",
		Metadata:    []byte(`{"old":"a","new":"b"}`),
		RequestID:   types.NullIDV7{IDV7: requestID, Valid: true},
		IpAddress:   &ip,
	}
}

func adminLogRow(l *repository.AdminLog) []any {
	return []any{
		l.ID, l.Admin, l.CreatedAt, l.Action, l.SubjectType, l.SubjectID,
		l.Metadata, l.RequestID, l.IpAddress,
	}
}

func adminLogListRow(l *repository.AdminLog, total int64) []any {
	return append(adminLogRow(l), total)
}
