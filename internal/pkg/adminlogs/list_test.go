package adminlogs_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_List(t *testing.T) {
	t.Run("happy path no filter", func(t *testing.T) {
		i, m := getInstance(t)

		dbLog := testDBAdminLog()
		m.read.ExpectQuery("-- name: SelectAdminLogs").
			WithArgs(
				int32(20), int32(0),
				types.NullIDV7{},
				repository.NullAdminLogAction{},
				repository.NullAdminLogSubjectType{},
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
			).
			WillReturnRows(
				pgxmock.NewRows(adminLogListColumns).AddRow(adminLogListRow(dbLog, 1)...),
			).
			Times(1)

		got, total, err := i.List(t.Context(), adminlogs.ListParams{Limit: 20})
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, got, 1)
		assert.Equal(t, dbLog.ID, got[0].ID())
	})

	t.Run("filters propagated", func(t *testing.T) {
		i, m := getInstance(t)

		admin := types.NewIDV7Random()
		action := repository.AdminLogActionDelete
		subjectType := repository.AdminLogSubjectTypeWorkspace
		subjectID := "ws-1"
		from := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)

		m.read.ExpectQuery("-- name: SelectAdminLogs").
			WithArgs(
				int32(50), int32(10),
				types.NullIDV7{IDV7: admin, Valid: true},
				repository.NullAdminLogAction{AdminLogAction: action, Valid: true},
				repository.NullAdminLogSubjectType{AdminLogSubjectType: subjectType, Valid: true},
				db.FromString(subjectID),
				db.FromTime(from),
				db.FromTime(to),
			).
			WillReturnRows(pgxmock.NewRows(adminLogListColumns)).
			Times(1)

		got, total, err := i.List(t.Context(), adminlogs.ListParams{
			Admin:       &admin,
			Action:      &action,
			SubjectType: &subjectType,
			SubjectID:   &subjectID,
			From:        &from,
			To:          &to,
			Limit:       50,
			Offset:      10,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Empty(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectAdminLogs").
			WithArgs(
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(),
			).
			WillReturnError(assert.AnError)

		got, total, err := i.List(t.Context(), adminlogs.ListParams{Limit: 10})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
		assert.Equal(t, int64(0), total)
	})
}
