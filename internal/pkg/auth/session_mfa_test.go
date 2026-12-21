package auth_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_I_MFAPassed(t *testing.T) {
	t.Run("marks the session and drops it from the cache", func(t *testing.T) {
		i, mocks := getInstance(t)
		id := types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionMFAPassed").WithArgs(id).WillReturnRows(
			mocks.write.NewRows(testhelpers.SessionColumns).
				AddRow(testhelpers.SessionRow(id, types.NewIDV7Random(), time.Now(), time.Now(),
					time.Now().
						Add(time.Hour),
					false, types.NullIDV7{}, "password", true, db.FromStringPTR(nil), time.Now())...),
		)
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return().Once()

		sess, err := i.MFAPassed(t.Context(), id)
		require.NoError(t, err)
		assert.True(t, sess.Mfa)
		assert.False(t, sess.Restricted.Valid)
	})

	t.Run("fails when the session cannot be updated", func(t *testing.T) {
		i, mocks := getInstance(t)
		id := types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionMFAPassed").WithArgs(id).WillReturnError(errors.New("boom"))

		_, err := i.MFAPassed(t.Context(), id)
		require.Error(t, err)
	})
}

func Test_I_Reauthenticated(t *testing.T) {
	i, mocks := getInstance(t)
	id := types.NewIDV7Random()
	now := time.Now()

	mocks.write.ExpectQuery("-- name: UpdateSessionReauthenticated").WithArgs(id).WillReturnRows(
		mocks.write.NewRows(testhelpers.SessionColumns).
			AddRow(testhelpers.SessionRow(id, types.NewIDV7Random(), now, now,
				now.Add(time.Hour), false, types.NullIDV7{}, "password", false, db.FromStringPTR(nil), now)...),
	)
	mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return().Once()

	sess, err := i.Reauthenticated(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, now, sess.AuthenticatedAt)
}

func Test_I_AuthenticatedAt(t *testing.T) {
	i, mocks := getInstance(t)
	id := types.NewIDV7Random()
	now := time.Now()
	confirmed := now.Add(-2 * time.Minute)

	mocks.write.ExpectQuery("-- name: UpdateSessionAuthenticatedAt").WithArgs(confirmed, id).WillReturnRows(
		mocks.write.NewRows(testhelpers.SessionColumns).
			AddRow(testhelpers.SessionRow(id, types.NewIDV7Random(), now, now,
				now.Add(time.Hour), false, types.NullIDV7{}, "password", false, db.FromStringPTR(nil), confirmed)...),
	)
	mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return().Once()

	sess, err := i.AuthenticatedAt(t.Context(), id, confirmed)
	require.NoError(t, err)
	assert.Equal(t, confirmed, sess.AuthenticatedAt)
}

func TestRecentlyAuthenticated(t *testing.T) {
	now := time.Now()
	assert.True(t, auth.RecentlyAuthenticated(&repository.Session{AuthenticatedAt: now.Add(-time.Minute)}, now))
	assert.False(
		t,
		auth.RecentlyAuthenticated(&repository.Session{AuthenticatedAt: now.Add(-auth.RecentAuthWindow)}, now),
	)
	assert.False(t, auth.RecentlyAuthenticated(nil, now))
}
