package auth_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_I_RenameSession(t *testing.T) {
	sessionRow := func(id, user types.IDV7, name pgtype.Text) []any {
		row := testhelpers.SessionRow(id, user, time.Now(), time.Now(), time.Now().Add(time.Hour), false,
			types.NullIDV7{}, "password", false, pgtype.Text{}, time.Now())
		row[len(row)-1] = name
		return row
	}

	t.Run("names it, forgets it and tells the user's sockets", func(t *testing.T) {
		i, mocks := getInstance(t)
		id, user := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionName").WithArgs(id, db.FromString("Work laptop")).
			WillReturnRows(mocks.write.NewRows(testhelpers.SessionColumns).
				AddRow(sessionRow(id, user, db.FromString("Work laptop"))...))
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return().Once()
		mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(m messages.Message) bool {
			renamed, ok := m.(*messages.SessionRenamed)
			return ok && renamed.SessionID == id && renamed.UserID == user
		})).Return(types.NewIDV7Random(), nil).Once()

		sess, err := i.RenameSession(t.Context(), id, "Work laptop")
		require.NoError(t, err)
		assert.Equal(t, db.FromString("Work laptop"), sess.Name)
		require.NoError(t, mocks.write.ExpectationsWereMet())
	})

	t.Run("an empty name clears it", func(t *testing.T) {
		i, mocks := getInstance(t)
		id, user := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionName").WithArgs(id, pgtype.Text{}).
			WillReturnRows(mocks.write.NewRows(testhelpers.SessionColumns).AddRow(sessionRow(id, user, pgtype.Text{})...))
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return().Once()
		mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()

		sess, err := i.RenameSession(t.Context(), id, "")
		require.NoError(t, err)
		assert.False(t, sess.Name.Valid)
	})

	t.Run("an ended session is not found", func(t *testing.T) {
		i, mocks := getInstance(t)
		id := types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionName").WithArgs(id, db.FromString("Phone")).
			WillReturnError(db.ErrNoRows)

		_, err := i.RenameSession(t.Context(), id, "Phone")
		require.ErrorIs(t, err, auth.ErrSessionNotFound)
	})
}
