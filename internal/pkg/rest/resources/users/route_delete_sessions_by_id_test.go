package users_test

import (
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleDeleteSessionsByID(t *testing.T) {
	inTX := mock.MatchedBy(func(tx pgx.Tx) bool { return tx != nil })
	adminInput := func(t *testing.T, user types.IDV7) users.DeleteSessionsByIDInput {
		t.Helper()
		return users.DeleteSessionsByIDInput{AuthenticatedUser: signedIn(t), ID: user}
	}
	logged := func(user types.IDV7, count string) any {
		return mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == repository.AdminLogActionUpdate &&
				p.SubjectType == repository.AdminLogSubjectTypeUser &&
				p.SubjectID == user.String() &&
				p.Metadata["sessions"] == "ended" && p.Metadata["count"] == count
		})
	}

	t.Run("signs a user out everywhere, logs it and mails them", func(t *testing.T) {
		r, m := getInstance(t)
		target := testhelpers.GetTestUser(t, types.NewIDV7Random())
		in := adminInput(t, types.NewIDV7Random())
		in.ID = target.ID()
		ended := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}

		m.users.On("Get", mock.Anything, target.ID()).Return(target, nil).Once()
		m.write.ExpectBegin()
		m.auth.On("EndOtherSessions", mock.Anything, target.ID(), types.NullIDV7{}, auth.EndReasonEndedByAdmin, inTX).
			Return(ended, nil).Once()
		m.adminLogs.On("Create", mock.Anything, logged(target.ID(), "2"), inTX).
			Return(&adminlogs.AdminLog{}, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Template == "sessions_ended_by_admin" && msg.Recipient == target.ID() && !msg.Workspace.Valid
		}), inTX).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		m.auth.On("ForgetSessions", mock.Anything, ended).Return().Once()

		resp, err := r.HandleDeleteSessionsByID(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, users.EndedSessionsOutput{Ended: 2}, resp.Response)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("oneself keeps the current session, without a mail", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminInput(t, types.NewIDV7Random())
		in.ID = in.User.ID()
		ended := []types.IDV7{types.NewIDV7Random()}

		m.users.On("Get", mock.Anything, in.ID).Return(in.User, nil).Once()
		m.write.ExpectBegin()
		m.auth.On("EndOtherSessions", mock.Anything, in.ID, types.NewNullIDV7FromIDV7(&in.Session.ID),
			auth.EndReasonEndedByAdmin, inTX).Return(ended, nil).Once()
		m.adminLogs.On("Create", mock.Anything, logged(in.ID, "1"), inTX).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		m.auth.On("ForgetSessions", mock.Anything, ended).Return().Once()

		resp, err := r.HandleDeleteSessionsByID(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, users.EndedSessionsOutput{Ended: 1}, resp.Response)
		m.mailing.AssertNotCalled(t, "NewMail")
	})

	t.Run("none to end, logged without a mail", func(t *testing.T) {
		r, m := getInstance(t)
		target := testhelpers.GetTestUser(t, types.NewIDV7Random())
		in := adminInput(t, target.ID())

		m.users.On("Get", mock.Anything, target.ID()).Return(target, nil).Once()
		m.write.ExpectBegin()
		m.auth.On("EndOtherSessions", mock.Anything, target.ID(), types.NullIDV7{}, auth.EndReasonEndedByAdmin, inTX).
			Return([]types.IDV7(nil), nil).Once()
		m.adminLogs.On("Create", mock.Anything, logged(target.ID(), "0"), inTX).
			Return(&adminlogs.AdminLog{}, nil).
			Once()
		m.write.ExpectCommit()
		m.auth.On("ForgetSessions", mock.Anything, []types.IDV7(nil)).Return().Once()

		resp, err := r.HandleDeleteSessionsByID(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, users.EndedSessionsOutput{Ended: 0}, resp.Response)
		m.mailing.AssertNotCalled(t, "NewMail")
	})

	t.Run("unknown user", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminInput(t, types.NewIDV7Random())

		m.users.On("Get", mock.Anything, in.ID).Return(nil, usersPkg.ErrNoSuchUser).Once()

		_, err := r.HandleDeleteSessionsByID(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
