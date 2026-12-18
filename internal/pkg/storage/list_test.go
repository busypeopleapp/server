package storage_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
)

var listColumns = []string{
	"id", "is_default", "type", "name", "settings", "used_bytes",
	"created_at", "updated_at", "full_count",
}

func listRow(s *repository.Storage, total int64) []any {
	return []any{
		s.ID, s.IsDefault, s.Type, s.Name, s.Settings, s.UsedBytes,
		s.CreatedAt, s.UpdatedAt, total,
	}
}

func Test_Instance_List(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBStorage()
		m.read.ExpectQuery("-- name: SelectStorages").
			WithArgs(int32(10), int32(0), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(listColumns).AddRow(listRow(row, 1)...)).
			Times(1)

		got, total, err := i.List(t.Context(), storage.ListParams{
			Limit:  10,
			Offset: 0,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, got, 1)
		assert.Equal(t, "primary", got[0].Name())
	})

	t.Run("with name + type + order_desc filters", func(t *testing.T) {
		i, m := getInstance(t)

		needle := "prim"
		typ := repository.StorageTypeS3

		s3Row := testDBStorage()
		s3Row.Type = repository.StorageTypeS3

		m.read.ExpectQuery("-- name: SelectStorages").
			WithArgs(
				int32(20), int32(40),
				db.FromString(needle),
				repository.NullStorageType{StorageType: typ, Valid: true},
				db.FromString(string(storage.OrderName)),
				db.FromBool(true),
			).
			WillReturnRows(pgxmock.NewRows(listColumns).AddRow(listRow(s3Row, 1)...)).
			Times(1)

		got, total, err := i.List(t.Context(), storage.ListParams{
			Limit:     20,
			Offset:    40,
			Name:      &needle,
			Type:      &typ,
			Order:     storage.OrderName,
			OrderDesc: true,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, got, 1)
		assert.Equal(t, repository.StorageTypeS3, got[0].Type())
	})

	t.Run("empty result", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStorages").
			WithArgs(int32(10), int32(0), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(listColumns)).
			Times(1)

		got, total, err := i.List(t.Context(), storage.ListParams{Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Empty(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStorages").
			WithArgs(int32(10), int32(0), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		got, total, err := i.List(t.Context(), storage.ListParams{Limit: 10})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Equal(t, int64(0), total)
		assert.Nil(t, got)
	})
}
