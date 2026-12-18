package workspaces_test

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
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleDeleteMemberSessions(t *testing.T) {
	inTX := mock.MatchedBy(func(tx pgx.Tx) bool { return tx != nil })
	memberInput := func(t *testing.T, user types.IDV7) workspaces.MemberInput {
		t.Helper()
		ws := testhelpers.GetTestWorkspace(t)
		in := workspaces.MemberInput{UserID: user}
		in.Workspace, in.WorkspaceID = ws, ws.ID()
		in.Session = *testhelpers.GetTestSession(t)
		in.User = testhelpers.GetTestUser(t)
		return in
	}
	logged := func(in workspaces.MemberInput, count string) any {
		return mock.MatchedBy(func(p adminlogs.CreateParams) bool {
			return p.Action == repository.AdminLogActionUpdate &&
				p.SubjectType == repository.AdminLogSubjectTypeWorkspaceMembers &&
				p.SubjectID == in.WorkspaceID.String() &&
				p.Metadata["user"] == in.UserID.String() &&
				p.Metadata["sessions"] == "ended" && p.Metadata["count"] == count
		})
	}

	t.Run("signs a member out of the workspace, logs it and mails them", func(t *testing.T) {
		r, m := getInstance(t)
		in := memberInput(t, types.NewIDV7Random())
		ended := []types.IDV7{types.NewIDV7Random()}

		expectPerson(t, m, in.UserID)
		m.ws.On("IsMember", mock.Anything, in.WorkspaceID, in.UserID).Return(true, nil).Once()
		m.write.ExpectBegin()
		m.auth.On("EndWorkspaceSessions", mock.Anything, in.UserID, in.WorkspaceID, types.NullIDV7{},
			auth.EndReasonEndedByAdmin, inTX).Return(ended, nil).Once()
		m.adminLogs.On("Create", mock.Anything, logged(in, "1"), inTX).Return(&adminlogs.AdminLog{}, nil).Once()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.users.On("Get", mock.Anything, in.UserID, inTX).Return(testhelpers.GetTestUser(t, in.UserID), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Template == "sessions_ended_by_admin" && msg.Recipient == in.UserID &&
				msg.Workspace.Valid && msg.Workspace.IDV7 == in.WorkspaceID
		}), inTX).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()
		m.auth.On("ForgetSessions", mock.Anything, ended).Return().Once()

		resp, err := r.HandleDeleteMemberSessions(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, workspaces.EndedSessionsOutput{Ended: 1}, resp.Response)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("oneself keeps the current session, without a mail", func(t *testing.T) {
		r, m := getInstance(t)
		in := memberInput(t, types.NewIDV7Random())
		in.UserID = in.Session.User

		expectPerson(t, m, in.UserID)
		m.ws.On("IsMember", mock.Anything, in.WorkspaceID, in.UserID).Return(true, nil).Once()
		m.write.ExpectBegin()
		m.auth.On("EndWorkspaceSessions", mock.Anything, in.UserID, in.WorkspaceID,
			types.NewNullIDV7FromIDV7(&in.Session.ID), auth.EndReasonEndedByAdmin, inTX).
			Return([]types.IDV7{types.NewIDV7Random()}, nil).Once()
		m.adminLogs.On("Create", mock.Anything, logged(in, "1"), inTX).Return(&adminlogs.AdminLog{}, nil).Once()
		m.write.ExpectCommit()
		m.auth.On("ForgetSessions", mock.Anything, mock.Anything).Return().Once()

		_, err := r.HandleDeleteMemberSessions(t.Context(), in)
		require.NoError(t, err)
		m.mailing.AssertNotCalled(t, "NewMail")
	})

	t.Run("not a member", func(t *testing.T) {
		r, m := getInstance(t)
		in := memberInput(t, types.NewIDV7Random())

		expectPerson(t, m, in.UserID)
		m.ws.On("IsMember", mock.Anything, in.WorkspaceID, in.UserID).Return(false, nil).Once()

		_, err := r.HandleDeleteMemberSessions(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
