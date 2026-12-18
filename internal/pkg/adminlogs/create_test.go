package adminlogs_test

import (
	"net/netip"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Create(t *testing.T) {
	t.Run("happy path with full payload", func(t *testing.T) {
		i, m := getInstance(t)

		admin := types.NewIDV7Random()
		requestID := types.NewIDV7Random()
		ip := netip.MustParseAddr("203.0.113.7")

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionUpdate,
				repository.AdminLogSubjectTypeSetting,
				"smtp_host",
				[]byte(`{"new":"b","old":"a"}`),
				types.NullIDV7{IDV7: admin, Valid: true},
				types.NullIDV7{IDV7: requestID, Valid: true},
				&ip,
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		recorded := testhelpers.WatchMetric(t, "bp_adminlogs_entries_total",
			"action", string(repository.AdminLogActionUpdate),
			"subject_type", string(repository.AdminLogSubjectTypeSetting))
		got, err := i.Create(t.Context(), adminlogs.CreateParams{
			Admin:       &admin,
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeSetting,
			SubjectID:   "smtp_host",
			Metadata:    map[string]string{"old": "a", "new": "b"},
			RequestID:   &requestID,
			IPAddress:   &ip,
		})
		require.NoError(t, err)
		assert.Equal(t, dbLog.ID, got.ID())
		recorded(1)
	})

	t.Run("nil metadata stores empty object", func(t *testing.T) {
		i, m := getInstance(t)

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionRead,
				repository.AdminLogSubjectTypeUser,
				"u-1",
				[]byte("{}"),
				types.NullIDV7{},
				types.NullIDV7{},
				(*netip.Addr)(nil),
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(t.Context(), adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
		})
		require.NoError(t, err)
	})

	t.Run("falls back to request ID from requestid middleware", func(t *testing.T) {
		i, m := getInstance(t)

		providedID := types.NewIDV7Random()
		ctx := testhelpers.RequestIDContext(t.Context(), t, providedID)

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionRead,
				repository.AdminLogSubjectTypeUser,
				"u-1",
				[]byte("{}"),
				types.NullIDV7{},
				types.NullIDV7{IDV7: providedID, Valid: true},
				(*netip.Addr)(nil),
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(ctx, adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
		})
		require.NoError(t, err)
	})

	t.Run("explicit request ID overrides middleware", func(t *testing.T) {
		i, m := getInstance(t)

		ctxID := types.NewIDV7Random()
		explicitID := types.NewIDV7Random()
		ctx := testhelpers.RequestIDContext(t.Context(), t, ctxID)

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionRead,
				repository.AdminLogSubjectTypeUser,
				"u-1",
				[]byte("{}"),
				types.NullIDV7{},
				types.NullIDV7{IDV7: explicitID, Valid: true},
				(*netip.Addr)(nil),
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(ctx, adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
			RequestID:   &explicitID,
		})
		require.NoError(t, err)
	})

	t.Run("falls back to ip from remoteaddr middleware", func(t *testing.T) {
		i, m := getInstance(t)

		ctx := testhelpers.RemoteAddrContext(t.Context(), t, "203.0.113.7")
		expected := netip.MustParseAddr("203.0.113.7")

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionRead,
				repository.AdminLogSubjectTypeUser,
				"u-1",
				[]byte("{}"),
				types.NullIDV7{},
				types.NullIDV7{},
				&expected,
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(ctx, adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
		})
		require.NoError(t, err)
	})

	t.Run("explicit ip overrides remoteaddr middleware", func(t *testing.T) {
		i, m := getInstance(t)

		ctx := testhelpers.RemoteAddrContext(t.Context(), t, "10.0.0.1")
		explicit := netip.MustParseAddr("203.0.113.99")

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionRead,
				repository.AdminLogSubjectTypeUser,
				"u-1",
				[]byte("{}"),
				types.NullIDV7{},
				types.NullIDV7{},
				&explicit,
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(ctx, adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
			IPAddress:   &explicit,
		})
		require.NoError(t, err)
	})

	t.Run("zero ip address from middleware stays nil", func(t *testing.T) {
		i, m := getInstance(t)

		ctx := testhelpers.RemoteAddrContext(t.Context(), t, "")

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionRead,
				repository.AdminLogSubjectTypeUser,
				"u-1",
				[]byte("{}"),
				types.NullIDV7{},
				types.NullIDV7{},
				(*netip.Addr)(nil),
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(ctx, adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
		})
		require.NoError(t, err)
	})

	t.Run("ctx fallbacks resolved together", func(t *testing.T) {
		i, m := getInstance(t)

		admin := types.NewIDV7Random()
		reqID := types.NewIDV7Random()
		ctx := testhelpers.RequestIDContext(t.Context(), t, reqID)
		ctx = testhelpers.RemoteAddrContext(ctx, t, "203.0.113.7")
		expected := netip.MustParseAddr("203.0.113.7")

		dbLog := testDBAdminLog()
		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				repository.AdminLogActionUpdate,
				repository.AdminLogSubjectTypeSetting,
				"smtp_host",
				[]byte("{}"),
				types.NullIDV7{IDV7: admin, Valid: true},
				types.NullIDV7{IDV7: reqID, Valid: true},
				&expected,
			).
			WillReturnRows(pgxmock.NewRows(adminLogColumns).AddRow(adminLogRow(dbLog)...)).
			Times(1)

		_, err := i.Create(ctx, adminlogs.CreateParams{
			Admin:       &admin,
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeSetting,
			SubjectID:   "smtp_host",
		})
		require.NoError(t, err)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectQuery("-- name: InsertAdminLog").
			WithArgs(
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(),
			).
			WillReturnError(assert.AnError)

		got, err := i.Create(t.Context(), adminlogs.CreateParams{
			Action:      repository.AdminLogActionRead,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   "u-1",
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}
