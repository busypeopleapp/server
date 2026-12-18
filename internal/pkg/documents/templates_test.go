package documents_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Instance_NotifyFollowers(t *testing.T) {
	ws, doc, author, follower := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	msg := &messages.DocumentVersionCreated{
		DocumentID: doc, WorkspaceID: ws, Version: 4, ActorID: types.NewNullIDV7FromIDV7(&author),
	}

	t.Run("followers but the author are notified", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		m.write.ExpectQuery("-- name: SelectFollowers").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(author).AddRow(follower))
		m.write.ExpectQuery("-- name: SelectDocumentByID").WithArgs(doc).
			WillReturnRows(m.write.NewRows(documentRowColumns).AddRow(docRow{ID: doc, Workspace: ws}.values()...))
		m.write.ExpectQuery("-- name: SelectActiveMembersAmong").WithArgs(ws, []types.IDV7{follower}).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(follower))
		w := wsMocks.NewWorkspace(t)
		m.workspaces.On("Get", mock.Anything, ws, mock.Anything).Return(w, nil).Once()
		w.On("IsAdmin", mock.Anything, follower, mock.Anything).Return(true, nil).Once()
		m.notifs.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return assert.Equal(t, []types.IDV7{follower}, p.Users) && p.Kind == documents.NotificationUpdated &&
				*p.Actor == author
		})).Return(nil, nil).Once()

		require.NoError(t, i.NotifyFollowers(t.Context(), tx, msg))
	})

	t.Run("the author alone following is not notified", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		m.write.ExpectQuery("-- name: SelectFollowers").WithArgs(doc).
			WillReturnRows(pgxmock.NewRows([]string{"user"}).AddRow(author))
		require.NoError(t, i.NotifyFollowers(t.Context(), tx, msg))
	})
}
