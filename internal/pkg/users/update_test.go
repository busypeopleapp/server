package users_test

import (
	"errors"
	"testing"
	"time"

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
	authMock "busypeople.tech/server/testhelpers/mocks/internals/users"
)

var updateUserColumns = []string{
	"id", "email", "password", "instance_admin",
	"created_at", "updated_at", "active", "locale", "time_zone", "kind",
}

// Test_UserInstance_Update covers the user-instance method directly: the
// caller fetches the user via i.Get (no outer transaction) and then calls
// usr.Update, which begins its own transaction and runs UpdateUser +
// broker.Publish + adminLogs.Create atomically.
func Test_UserInstance_Update(t *testing.T) {
	userID := types.NewIDV7Random()
	now := time.Now()

	baseRow := func() *pgxmock.Rows {
		return pgxmock.NewRows(userColumns).
			AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson)
	}

	expectGetOnRead := func(t *testing.T, m *mocks) {
		t.Helper()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(userID).WillReturnRows(baseRow()).Times(1)
		expectCacheOnceUser(t, m, userID)
	}

	adminRow := func() *pgxmock.Rows {
		return pgxmock.NewRows(userColumns).
			AddRow(userID, "alice@example.com", nil, true, now, now, true, nil, nil, repository.UserKindPerson)
	}

	expectGetOnReadAdmin := func(t *testing.T, m *mocks) {
		t.Helper()
		m.read.ExpectQuery("-- name: SelectUserByID").
			WithArgs(userID).WillReturnRows(adminRow()).Times(1)
		expectCacheOnceUser(t, m, userID)
	}

	t.Run("update password", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		ph.On("ValidatePassword", mock.Anything, "newPassword1!").Return(nil).Once()
		ph.On("CryptPassword", "newPassword1!").Return("hashed", nil).Once()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, db.FromString("hashed"), pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", "hashed", false, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
		expectBrokerUserUpdated(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		m.write.ExpectCommit()

		m.cache.On("Delete", mock.Anything, mock.Anything).Twice()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		err = usr.Update(t.Context(), ph, users.UpdateParams{
			Password: new("newPassword1!"),
		})
		require.NoError(t, err)
		assert.True(t, usr.HasPassword())
	})

	t.Run("password validation error short-circuits before tx", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		ph.On("ValidatePassword", mock.Anything, "weak").
			Return(errors.New("too weak")).Once()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		err = usr.Update(t.Context(), ph, users.UpdateParams{
			Password: new("weak"),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "too weak")
	})

	t.Run("password crypt error short-circuits before tx", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		ph.On("ValidatePassword", mock.Anything, "password").Return(nil).Once()
		ph.On("CryptPassword", "password").Return("", errors.New("crypt failed")).Once()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		err = usr.Update(t.Context(), ph, users.UpdateParams{
			Password: new("password"),
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to hash password")
	})

	t.Run("update instance admin grants", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, db.FromBool(true), pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", nil, true, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
		expectBrokerUserUpdated(t, m, userID)
		expectBrokerInstanceAdminGranted(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		expectAdminLogInstanceAdminTransition(t, m, userID, true, nil)
		m.write.ExpectCommit()

		m.cache.On("Delete", mock.Anything, mock.Anything).Twice()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, usr.InstanceAdmin())

		err = usr.Update(t.Context(), ph, users.UpdateParams{
			InstanceAdmin: new(true),
		})
		require.NoError(t, err)
		assert.True(t, usr.InstanceAdmin())
	})

	t.Run("update instance admin revokes", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnReadAdmin(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, db.FromBool(false), pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
		expectBrokerUserUpdated(t, m, userID)
		expectBrokerInstanceAdminRevoked(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		expectAdminLogInstanceAdminTransition(t, m, userID, false, nil)
		m.write.ExpectCommit()

		m.cache.On("Delete", mock.Anything, mock.Anything).Twice()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)
		assert.True(t, usr.InstanceAdmin())

		err = usr.Update(t.Context(), ph, users.UpdateParams{
			InstanceAdmin: new(false),
		})
		require.NoError(t, err)
		assert.False(t, usr.InstanceAdmin())
	})

	t.Run("update instance admin no-op skips event", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, db.FromBool(false), pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
		expectBrokerUserUpdated(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		m.write.ExpectCommit()

		m.cache.On("Delete", mock.Anything, mock.Anything).Twice()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)
		assert.False(t, usr.InstanceAdmin())

		err = usr.Update(t.Context(), ph, users.UpdateParams{
			InstanceAdmin: new(false),
		})
		require.NoError(t, err)
		assert.False(t, usr.InstanceAdmin())
	})

	t.Run("update active and locale with acting admin", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)
		admin := types.NewIDV7Random()

		expectGetOnRead(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, pgtype.Bool{}, db.FromBool(false),
				repository.NullLocale{Valid: true, Locale: repository.LocaleFrFR}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", nil, false, now, now, false, string(repository.LocaleFrFR), nil, repository.UserKindPerson),
			).Times(1)
		// Other tabs follow the new language.
		m.broker.On("Publish", t.Context(), broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.UserUpdated) bool {
				return msg.UserID == userID && msg.Locale == string(repository.LocaleFrFR)
			}), mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectAdminLogUserUpdated(t, m, userID, &admin)
		m.write.ExpectCommit()

		m.cache.On("Delete", mock.Anything, mock.Anything).Twice()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		locale := repository.LocaleFrFR
		err = usr.Update(t.Context(), ph, users.UpdateParams{
			Active: new(false),
			Locale: &locale,
			Admin:  &admin,
		})
		require.NoError(t, err)
		assert.False(t, usr.Active())
	})

	t.Run("update db error rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		err = usr.Update(t.Context(), ph, users.UpdateParams{})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update user")
	})

	t.Run("a time zone is set, cleared, and checked", func(t *testing.T) {
		for _, c := range []struct {
			patch types.Patch[string]
			clear bool
			value pgtype.Text
			row   any
			want  *string
		}{
			{types.Patch[string]{Set: true, Value: new("Europe/Paris")}, false, db.FromString("Europe/Paris"),
				"Europe/Paris", new("Europe/Paris")},
			{types.Patch[string]{Set: true}, true, pgtype.Text{}, nil, nil},
		} {
			i, m := getInstance(t)
			ph := authMock.NewAuthHandler(t)
			expectGetOnRead(t, m)
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: UpdateUser").
				WithArgs(userID, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, c.clear, c.value).
				WillReturnRows(pgxmock.NewRows(updateUserColumns).
					AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, c.row, repository.UserKindPerson),
				).Times(1)
			m.broker.On("Publish", t.Context(), broker.ChannelNormal,
				mock.MatchedBy(func(msg *messages.UserUpdated) bool {
					return msg.UserID == userID && assert.Equal(t, c.want, msg.TimeZone)
				}), mock.Anything,
			).Return(types.NewIDV7Random(), nil).Once()
			expectAdminLogUserUpdated(t, m, userID, nil)
			m.write.ExpectCommit()
			m.cache.On("Delete", mock.Anything, mock.Anything).Twice()

			usr, err := i.Get(t.Context(), userID)
			require.NoError(t, err)
			require.NoError(t, usr.Update(t.Context(), ph, users.UpdateParams{TimeZone: c.patch}))
			assert.Equal(t, c.want, usr.TimeZone())
		}

		i, m := getInstance(t)
		expectGetOnRead(t, m)
		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)
		klingon := repository.Locale("tlh_QO")
		err = usr.Update(t.Context(), authMock.NewAuthHandler(t), users.UpdateParams{Locale: &klingon})
		require.ErrorIs(t, err, users.ErrInvalidLocale, "an unsupported locale")
		for _, tz := range []string{"Mars/Olympus", "", "Local"} {
			err = usr.Update(t.Context(), authMock.NewAuthHandler(t), users.UpdateParams{
				TimeZone: types.Patch[string]{Set: true, Value: &tz},
			})
			require.ErrorIs(t, err, users.ErrInvalidTimeZone, tz)
		}
	})

	t.Run("broker publish error rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
		m.broker.On("Publish",
			t.Context(), broker.ChannelNormal, mock.Anything, mock.Anything,
		).Return(types.IDV7{}, assert.AnError).Once()
		m.write.ExpectRollback()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		err = usr.Update(t.Context(), ph, users.UpdateParams{})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to publish user updated message")
	})

	t.Run("admin log error rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		expectGetOnRead(t, m)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, pgtype.Text{}, pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
		expectBrokerUserUpdated(t, m, userID)
		m.adminLogs.On("Create",
			t.Context(), mock.Anything, mock.Anything,
		).Return(nil, assert.AnError).Once()
		m.write.ExpectRollback()

		usr, err := i.Get(t.Context(), userID)
		require.NoError(t, err)

		err = usr.Update(t.Context(), ph, users.UpdateParams{})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to create admin log entry")
	})
}

// Test_Instance_Update covers the handler-level orchestration: Get and the
// underlying update share the same transaction so the read-modify-write
// pair is atomic. The publish + audit log writes happen inside
// (*UserInstance).Update.
func Test_Instance_Update(t *testing.T) {
	userID := types.NewIDV7Random()
	now := time.Now()

	// When Instance.Update opens its own transaction, Get runs through it,
	// so SelectUserByID hits the write connection's mock.
	expectGet := func(t *testing.T, m *mocks) {
		t.Helper()
		m.write.ExpectQuery("-- name: SelectUserByID").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows(userColumns).
				AddRow(userID, "alice@example.com", nil, false, now, now, true, nil, nil, repository.UserKindPerson)).
			Times(1)
		expectCacheOnceUser(t, m, userID)
	}

	expectUpdateRow := func(m *mocks, ph *authMock.AuthHandler) {
		ph.On("ValidatePassword", mock.Anything, "newPassword1!").Return(nil).Once()
		ph.On("CryptPassword", "newPassword1!").Return("hashed", nil).Once()
		m.write.ExpectQuery("-- name: UpdateUser").
			WithArgs(userID, db.FromString("hashed"), pgtype.Bool{}, pgtype.Bool{}, repository.NullLocale{}, false, pgtype.Text{}).
			WillReturnRows(pgxmock.NewRows(updateUserColumns).
				AddRow(userID, "alice@example.com", "hashed", false, now, now, true, nil, nil, repository.UserKindPerson),
			).Times(1)
	}

	expectCacheInvalidate := func(m *mocks) {
		m.cache.On("Delete", mock.Anything, mock.Anything).Twice()
	}

	t.Run("happy path with acting admin", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)
		admin := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectGet(t, m)
		expectUpdateRow(m, ph)
		expectBrokerUserUpdated(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, &admin)
		m.write.ExpectCommit()
		// Forgotten by the user's update, then once committed.
		expectCacheInvalidate(m)
		expectCacheInvalidate(m)

		usr, err := i.Update(t.Context(), ph, userID, users.UpdateParams{
			Password: new("newPassword1!"),
			Admin:    &admin,
		})
		require.NoError(t, err)
		assert.True(t, usr.HasPassword())
	})

	t.Run("happy path without acting admin", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		m.write.ExpectBegin()
		expectGet(t, m)
		expectUpdateRow(m, ph)
		expectBrokerUserUpdated(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		m.write.ExpectCommit()
		// Forgotten by the user's update, then once committed.
		expectCacheInvalidate(m)
		expectCacheInvalidate(m)

		_, err := i.Update(t.Context(), ph, userID, users.UpdateParams{
			Password: new("newPassword1!"),
		})
		require.NoError(t, err)
	})

	t.Run("get error short-circuits and rolls back", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		m.write.ExpectBegin()
		expectCacheOnceUserError(t, m, userID, db.ErrNoRows)
		m.write.ExpectRollback()

		got, err := i.Update(t.Context(), ph, userID, users.UpdateParams{
			Password: new("newPassword1!"),
		})
		require.ErrorIs(t, err, users.ErrNoSuchUser)
		assert.Nil(t, got)
	})

	t.Run("commit error is reported", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		m.write.ExpectBegin()
		expectGet(t, m)
		expectUpdateRow(m, ph)
		expectBrokerUserUpdated(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		// Inner UserInstance.Update reuses Instance.Update's tx and so
		// invalidates the cache before returning; the outer Commit fails
		// afterwards.
		expectCacheInvalidate(m)
		m.write.ExpectCommit().WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		got, err := i.Update(t.Context(), ph, userID, users.UpdateParams{
			Password: new("newPassword1!"),
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to commit transaction")
		assert.Nil(t, got)
	})

	t.Run("begin error short-circuits", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		m.write.ExpectBegin().WillReturnError(assert.AnError)

		got, err := i.Update(t.Context(), ph, userID, users.UpdateParams{})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to begin transaction")
		assert.Nil(t, got)
	})

	t.Run("reuses caller-provided transaction without committing", func(t *testing.T) {
		i, m := getInstance(t)
		ph := authMock.NewAuthHandler(t)

		m.write.ExpectBegin()
		expectGet(t, m)
		expectUpdateRow(m, ph)
		expectBrokerUserUpdated(t, m, userID)
		expectAdminLogUserUpdated(t, m, userID, nil)
		m.write.ExpectCommit()
		expectCacheInvalidate(m)

		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)

		got, err := i.Update(t.Context(), ph, userID, users.UpdateParams{
			Password: new("newPassword1!"),
		}, tx)
		require.NoError(t, err)
		assert.NotNil(t, got)

		require.NoError(t, tx.Commit(t.Context()))
	})
}

func expectBrokerUserUpdated(t testing.TB, m *mocks, userID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.UserUpdated) bool {
			return msg.UserID == userID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectBrokerInstanceAdminGranted(t testing.TB, m *mocks, userID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspaceGrantAdmin) bool {
			return !msg.WorkspaceID.Valid && msg.UserID == userID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectBrokerInstanceAdminRevoked(t testing.TB, m *mocks, userID types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		t.Context(),
		broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.WorkspaceRevokeAdmin) bool {
			return !msg.WorkspaceID.Valid && msg.UserID == userID
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectAdminLogInstanceAdminTransition(
	t testing.TB,
	m *mocks,
	userID types.IDV7,
	granted bool,
	admin *types.IDV7,
) {
	t.Helper()
	expectedAction := repository.AdminLogActionCreate
	if !granted {
		expectedAction = repository.AdminLogActionDelete
	}
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != expectedAction ||
				p.SubjectType != repository.AdminLogSubjectTypeWorkspaceAdmin ||
				p.SubjectID != "" ||
				p.Metadata["user"] != userID.String() {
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

func expectAdminLogUserUpdated(
	t testing.TB,
	m *mocks,
	userID types.IDV7,
	admin *types.IDV7,
) {
	t.Helper()
	m.adminLogs.On("Create",
		t.Context(),
		mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			if p.Action != repository.AdminLogActionUpdate ||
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
