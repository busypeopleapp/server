package initialization_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestCheckAdministrator_AlreadyExists(t *testing.T) {
	inst, m := getInstance(t, "")

	m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").
		WillReturnRows(
			pgxmock.NewRows([]string{"id", "email", "password", "instance_admin", "created_at", "updated_at", "active", "locale", "time_zone", "kind"}).
				AddRow(types.NewIDV7Random(), "admin@test.com", nil, true, time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson),
		)

	cont, err := inst.CheckAdministrator(t.Context())
	require.NoError(t, err)
	assert.False(t, cont, "should not continue when admin already exists")
}

func TestCheckAdministrator_DBError(t *testing.T) {
	inst, m := getInstance(t, "")

	m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").
		WillReturnError(errors.New("db connection failed"))

	cont, err := inst.CheckAdministrator(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get administrators")
	assert.False(t, cont)
}

func TestCheckAdministrator_CreatesAdmin(t *testing.T) {
	inst, m := getInstance(t, "admin@test.com\n")

	m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").
		WillReturnError(pgx.ErrNoRows)

	m.write.ExpectQuery("-- name: InsertUser").
		WithArgs(
			"admin@test.com",
			pgxmock.AnyArg(),          // hashed password
			true,                      // instance_admin
			true,                      // active
			pgxmock.AnyArg(),          // locale (zero value)
			repository.NullUserKind{}, // kind (default person)
		).
		WillReturnRows(
			pgxmock.NewRows([]string{"id", "email", "password", "instance_admin", "created_at", "updated_at", "active", "locale", "time_zone", "kind"}).
				AddRow(types.NewIDV7Random(), "admin@test.com", nil, true, time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson),
		)

	cont, err := inst.CheckAdministrator(t.Context())
	require.NoError(t, err)
	assert.True(t, cont, "should continue after creating admin")
}

func TestCheckAdministrator_CreateUserError(t *testing.T) {
	inst, m := getInstance(t, "admin@test.com\n")

	m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").
		WillReturnError(pgx.ErrNoRows)

	m.write.ExpectQuery("-- name: InsertUser").
		WithArgs(
			"admin@test.com",
			pgxmock.AnyArg(),
			true,
			true,
			pgxmock.AnyArg(),
			repository.NullUserKind{},
		).
		WillReturnError(errors.New("insert failed"))

	cont, err := inst.CheckAdministrator(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to create administrator")
	assert.False(t, cont)
}
