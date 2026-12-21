package testhelpers

import (
	"net/netip"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// GetTestSession returns a test session for use in tests.
// Session is associated with the test user returned by GetTestUser().
func GetTestSession(t testing.TB, long ...bool) *repository.Session {
	t.Helper()
	sessID, err := types.NewIDV7("31ddd7ea-4871-71fc-8aca-112332f11876")
	require.NoError(t, err)

	var longVal bool
	if len(long) > 0 && long[0] {
		longVal = true
	}
	user := GetTestUser(t)
	return &repository.Session{
		ID:         sessID,
		User:       user.ID(),
		Created:    time.Date(2023, 10, 1, 12, 0, 0, 0, time.UTC),
		Expiration: time.Date(2050, 10, 1, 14, 0, 0, 0, time.UTC),
		Updated:    time.Date(2023, 12, 1, 12, 0, 0, 0, time.UTC),
		Long:       longVal,
		Workspace:  types.NewNullIDV7FromIDV7(&sessID),
		Method:     "password",

		AuthenticatedAt: time.Date(2023, 10, 1, 12, 0, 0, 0, time.UTC),
		ClientKind:      "web",
		LastUsedAt:      time.Date(2023, 12, 1, 12, 0, 0, 0, time.UTC),
	}
}

// GetTestAdminSession returns a test session for use in tests.
// Session has no workspace and is associated with the test user returned by GetTestAdminUser().
func GetTestAdminSession(t testing.TB, long ...bool) *repository.Session {
	t.Helper()
	sessID, err := types.NewIDV7("31ddd7ea-4871-71fc-8aca-112332f11876")
	require.NoError(t, err)

	var longVal bool
	if len(long) > 0 && long[0] {
		longVal = true
	}
	user := GetTestAdminUser(t)
	return &repository.Session{
		ID:         sessID,
		User:       user.ID(),
		Created:    time.Date(2023, 10, 1, 12, 0, 0, 0, time.UTC),
		Expiration: time.Date(2050, 10, 1, 14, 0, 0, 0, time.UTC),
		Updated:    time.Date(2023, 12, 1, 12, 0, 0, 0, time.UTC),
		Long:       longVal,
	}
}

// ExpectGetSessionByID sets up the expectation for the SelectSessionByID query.
// The GetTestSession() result is returned if notFound is not specified or false.
// Else ErrNoRows is returned.
func ExpectGetSessionByID(t testing.TB, mockDB pgxmock.PgxConnIface, id types.IDV7, notFound ...bool) {
	t.Helper()

	expect := mockDB.ExpectQuery("-- name: SelectSessionByID").WithArgs(id)

	if len(notFound) > 0 && notFound[0] {
		expect.WillReturnError(db.ErrNoRows)
		return
	}
	sess := GetTestSession(t)
	expect.WillReturnRows(mockDB.NewRows(SessionColumns).
		AddRow(
			sess.ID,
			sess.User,
			sess.Created,
			sess.Updated,
			sess.Expiration,
			sess.Long,
			sess.Workspace,
			sess.Method,
			sess.Mfa,
			sess.Restricted,
			sess.AuthenticatedAt,
			sess.ClientKind,
			sess.ClientVersion,
			sess.UserAgent,
			sess.Ip,
			sess.Country,
			sess.Region,
			sess.City,
			sess.LastUsedAt,
			sess.EndReason,
			sess.Name,
			sess.DeviceName,
		)).Times(1)
}

// SessionColumns are the columns of a sessions row, in table order.
var SessionColumns = []string{
	"id", "user", "created", "updated", "expiration", "long", "workspace", "method",
	"mfa", "restricted", "authenticated_at",
	"client_kind", "client_version", "user_agent", "ip", "country", "region", "city",
	"last_used_at", "end_reason", "name", "device_name",
}

// SessionRow completes the values of the first 11 columns of a sessions
// row (up to authenticated_at) with those of the device columns: an
// unknown client, no user agent, IP, location, end reason, name or device
// name, used now.
func SessionRow(values ...any) []any {
	return append(values,
		"unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
		time.Now(), pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
	)
}
