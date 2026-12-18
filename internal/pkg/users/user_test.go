package users_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dbPkg "busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

func Test_UserFromDB(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	id := types.NewIDV7Random()

	data := &repository.User{
		ID:            id,
		Email:         "test@example.com",
		Active:        true,
		InstanceAdmin: true,
		Password:      dbPkg.NullString("hashed"),
		CreatedAt:     now,
		UpdatedAt:     now.Add(time.Hour),
	}

	usr := users.UserFromDB(data, nil, nil, nil, nil)

	assert.Equal(t, id, usr.ID())
	assert.Equal(t, "test@example.com", usr.Email())
	assert.True(t, usr.Active())
	assert.True(t, usr.InstanceAdmin())
	assert.True(t, usr.HasPassword())
	assert.Equal(t, "hashed", usr.Password())
	assert.Equal(t, now, usr.CreatedAt())
	assert.Equal(t, now.Add(time.Hour), usr.UpdatedAt())
}

func Test_UserFromDB_NoPassword(t *testing.T) {
	usr := users.UserFromDB(&repository.User{}, nil, nil, nil, nil)

	assert.False(t, usr.HasPassword())
	assert.Empty(t, usr.Password())
}

func Test_UserInstance_Locale(t *testing.T) {
	t.Run("default locale when not set", func(t *testing.T) {
		usr := users.UserFromDB(&repository.User{}, nil, nil, nil, nil)

		loc := usr.Locale()
		require.NotNil(t, loc)
		assert.Equal(t, i18n.DefaultLocale, loc)
	})

	t.Run("valid locale", func(t *testing.T) {
		usr := users.UserFromDB(&repository.User{
			Locale: repository.NullLocale{Valid: true, Locale: repository.LocaleFrFR},
		}, nil, nil, nil, nil)

		loc := usr.Locale()
		require.NotNil(t, loc)
		assert.Equal(t, repository.LocaleFrFR, loc.Code())
	})

	t.Run("invalid locale falls back to default", func(t *testing.T) {
		usr := users.UserFromDB(&repository.User{
			Locale: repository.NullLocale{Valid: true, Locale: "zz_ZZ"},
		}, nil, nil, nil, nil)

		loc := usr.Locale()
		require.NotNil(t, loc)
		assert.Equal(t, i18n.DefaultLocale, loc)
	})
}
