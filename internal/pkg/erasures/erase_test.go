package erasures_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

// eraseSteps are the erasure queries in their order, and whether they
// count their rows from a query (`:one`) or a command tag (`:execrows`).
var testNow = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

var eraseSteps = []struct {
	name  string
	query bool
	// userFirst is for the queries sqlc gives the user before the
	// workspace.
	userFirst bool
}{
	{"EraseChatEvents", false, false},
	{"EraseChatMessagesContents", true, false},
	{"EraseChatMessages", false, false},
	{"EraseChatMessagesMentions", true, true},
	{"EraseChatParticipation", true, false},
	{"AnonymizeChats", true, false},
	{"ErasePrivatePages", false, false},
	{"EraseTaskThreads", false, false},
	{"EraseCommentsBodies", true, false},
	{"EraseComments", true, false},
	{"EraseDocumentsPersonal", true, false},
	{"AnonymizeDocuments", true, true},
	{"AnonymizeDocumentsBlocks", false, true},
	{"AnonymizeDocumentsVersions", false, true},
	{"EraseCalendars", true, false},
	{"EraseGuestInvitations", true, false},
	{"EraseProjects", true, false},
	{"EraseFilesUploader", false, false},
	{"EraseMembership", true, false},
}

func Test_Instance_EraseOnce(t *testing.T) {
	ws, member := types.NewIDV7Random(), types.NewIDV7Random()
	expectLock := func(m mocks, locked bool) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs("workspaces.erasures").
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(locked))
	}
	expectList := func(m mocks) {
		m.write.ExpectQuery("-- name: SelectWorkspaceErasures").WithArgs(int32(10)).
			WillReturnRows(pgxmock.NewRows([]string{"workspace", "user", "requested_by", "requested_at"}).
				AddRow(ws, member, types.NullIDV7{}, testNow))
	}
	expectSteps := func(m mocks) {
		for _, s := range eraseSteps {
			args := []any{ws, member}
			if s.userFirst {
				args = []any{member, ws}
			}
			if s.query {
				m.write.ExpectQuery("-- name: " + s.name + " ").WithArgs(args...).
					WillReturnRows(pgxmock.NewRows([]string{"changed"}).AddRow(int64(2)))
				continue
			}
			m.write.ExpectExec("-- name: " + s.name + " ").WithArgs(args...).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		}
	}

	t.Run("deletes the files, then erases the rest and the erasure in one transaction", func(t *testing.T) {
		i, m := getInstance(t)
		gone, kept := types.NewIDV7Random(), types.NewIDV7Random()

		expectLock(m, true)
		expectList(m)
		m.write.ExpectQuery("-- name: SelectErasureFiles").WithArgs(ws, member).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(gone).AddRow(kept))
		// One deleted by a run cut short before is not an error.
		m.files.On("Delete", mock.Anything, gone).Return(files.ErrNoSuchFile).Once()
		m.files.On("Delete", mock.Anything, kept).Return(nil).Once()
		m.write.ExpectBegin()
		expectSteps(m)
		m.write.ExpectExec("-- name: DeleteWorkspaceErasure").WithArgs(ws, member).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.broker.On("Publish", mock.Anything, broker.ChannelChat,
			&messages.WorkspaceMemberErased{WorkspaceID: ws, UserID: member}, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		m.write.ExpectCommit()

		n, err := i.EraseOnce(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("a file that cannot be deleted leaves the erasure to the next run", func(t *testing.T) {
		i, m := getInstance(t)
		file := types.NewIDV7Random()

		expectLock(m, true)
		expectList(m)
		m.write.ExpectQuery("-- name: SelectErasureFiles").WithArgs(ws, member).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(file))
		m.files.On("Delete", mock.Anything, file).Return(assert.AnError).Once()
		m.write.ExpectCommit()

		n, err := i.EraseOnce(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("a failing step rolls the erasure back, for the next run", func(t *testing.T) {
		i, m := getInstance(t)

		expectLock(m, true)
		expectList(m)
		m.write.ExpectQuery("-- name: SelectErasureFiles").WithArgs(ws, member).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: EraseChatEvents ").WithArgs(ws, member).WillReturnError(assert.AnError)
		m.write.ExpectRollback()
		m.write.ExpectCommit()

		n, err := i.EraseOnce(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("another server running the erasures skips this run", func(t *testing.T) {
		i, m := getInstance(t)

		expectLock(m, false)
		m.write.ExpectRollback()

		n, err := i.EraseOnce(t.Context())
		require.NoError(t, err)
		assert.Zero(t, n)
	})
}
