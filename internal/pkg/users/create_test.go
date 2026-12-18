package users_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var insertUserColumns = []string{
	"id", "email", "password", "instance_admin",
	"created_at", "updated_at", "active", "locale", "time_zone", "kind",
}

func Test_Instance_Create(t *testing.T) {
	t.Run("happy path without locale", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("alice@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "alice@example.com", nil, false,
					usr.CreatedAt(), usr.UpdatedAt(), false, nil, nil, repository.UserKindPerson,
				),
			).Times(1)
		expectBrokerUserCreated(t, m, usr.ID())
		expectAdminLogUserCreated(t, m, usr.ID(), nil)
		m.write.ExpectCommit()

		created := testhelpers.WatchMetric(t, "bp_users_accounts_created_total")
		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "alice@example.com",
		})
		require.NoError(t, err)
		created(1)
		assert.Equal(t, "alice@example.com", got.Email())
		assert.False(t, got.Active())
	})

	t.Run("happy path with all fields and acting admin", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		admin := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("admin@example.com", db.FromString("hashed-pw"), true, true,
				repository.NullLocale{Valid: true, Locale: repository.LocaleEnUS}, repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "admin@example.com", "hashed-pw", true,
					usr.CreatedAt(), usr.UpdatedAt(), true,
					string(repository.LocaleEnUS), nil, repository.UserKindPerson,
				),
			).Times(1)
		expectBrokerUserCreated(t, m, usr.ID())
		expectAdminLogUserCreated(t, m, usr.ID(), &admin)
		m.write.ExpectCommit()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email:         "admin@example.com",
			Password:      "hashed-pw",
			InstanceAdmin: true,
			Active:        true,
			Locale:        repository.LocaleEnUS,
			Admin:         &admin,
		})
		require.NoError(t, err)
		assert.Equal(t, "admin@example.com", got.Email())
		assert.True(t, got.InstanceAdmin())
		assert.True(t, got.Active())
		assert.True(t, got.HasPassword())
	})

	t.Run("bot has the bot kind, no password and no admin rights", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("bot@example.com", pgtype.Text{}, false, true, repository.NullLocale{},
				repository.NullUserKind{Valid: true, UserKind: repository.UserKindBot}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "bot@example.com", nil, false,
					usr.CreatedAt(), usr.UpdatedAt(), true, nil, nil, repository.UserKindBot,
				),
			).Times(1)
		expectBrokerUserCreated(t, m, usr.ID())
		expectAdminLogUserCreated(t, m, usr.ID(), nil)
		m.write.ExpectCommit()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email:         "bot@example.com",
			Password:      "ignored",
			InstanceAdmin: true,
			Active:        true,
			Bot:           true,
		})
		require.NoError(t, err)
		assert.True(t, got.Bot())
		assert.False(t, got.HasPassword())
		assert.False(t, got.InstanceAdmin())
	})

	t.Run("email conflict rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("taken@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "taken@example.com",
		})
		require.ErrorIs(t, err, users.ErrEmailAlreadyExists)
		assert.Nil(t, got)
	})

	t.Run("database error rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("test@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "test@example.com",
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})

	t.Run("broker publish error rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("alice@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "alice@example.com", nil, false,
					usr.CreatedAt(), usr.UpdatedAt(), false, nil, nil, repository.UserKindPerson,
				),
			).Times(1)
		m.broker.On("Publish",
			t.Context(), broker.ChannelNormal, mock.Anything, mock.Anything,
		).Return(types.IDV7{}, assert.AnError).Once()
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "alice@example.com",
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to publish user created message")
		assert.Nil(t, got)
	})

	t.Run("admin log error rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("alice@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "alice@example.com", nil, false,
					usr.CreatedAt(), usr.UpdatedAt(), false, nil, nil, repository.UserKindPerson,
				),
			).Times(1)
		expectBrokerUserCreated(t, m, usr.ID())
		m.adminLogs.On("Create",
			t.Context(), mock.Anything, mock.Anything,
		).Return(nil, assert.AnError).Once()
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "alice@example.com",
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to create admin log entry")
		assert.Nil(t, got)
	})

	t.Run("commit error is reported", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("alice@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "alice@example.com", nil, false,
					usr.CreatedAt(), usr.UpdatedAt(), false, nil, nil, repository.UserKindPerson,
				),
			).Times(1)
		expectBrokerUserCreated(t, m, usr.ID())
		expectAdminLogUserCreated(t, m, usr.ID(), nil)
		m.write.ExpectCommit().WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "alice@example.com",
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to commit transaction")
		assert.Nil(t, got)
	})

	t.Run("begin error short-circuits", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin().WillReturnError(assert.AnError)

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "alice@example.com",
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to begin transaction")
		assert.Nil(t, got)
	})

	t.Run("reuses caller-provided transaction without committing", func(t *testing.T) {
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertUser").
			WithArgs("alice@example.com", pgxmock.AnyArg(), false, false, repository.NullLocale{}, repository.NullUserKind{}).
			WillReturnRows(pgxmock.NewRows(insertUserColumns).
				AddRow(
					usr.ID(), "alice@example.com", nil, false,
					usr.CreatedAt(), usr.UpdatedAt(), false, nil, nil, repository.UserKindPerson,
				),
			).Times(1)
		expectBrokerUserCreated(t, m, usr.ID())
		expectAdminLogUserCreated(t, m, usr.ID(), nil)
		m.write.ExpectCommit()

		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)

		got, err := i.Create(t.Context(), users.CreateParams{
			Email: "alice@example.com",
		}, tx)
		require.NoError(t, err)
		assert.NotNil(t, got)

		require.NoError(t, tx.Commit(t.Context()))
	})
}

func expectBrokerUserCreated(t testing.TB, m *mocks, userID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.UserCreated) bool {
			return msg.UserID == userID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogUserCreated(
	t testing.TB,
	m *mocks,
	userID types.IDV7,
	admin *types.IDV7,
) {
	t.Helper()
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionCreate ||
				p.SubjectType != repository.AdminLogSubjectTypeUser ||
				p.SubjectID != userID.String() {
				return false
			}
			if admin == nil {
				return p.Admin == nil
			}
			return p.Admin != nil && *p.Admin == *admin
		}),
		mock.Anything,
	).Return(nil, nil).Once()
}
