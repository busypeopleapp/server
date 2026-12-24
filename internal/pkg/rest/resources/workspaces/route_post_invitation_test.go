package workspaces_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_HandlePostInvitation(t *testing.T) {
	setup := func(t *testing.T) (*workspaces.Resources, *mocks, workspaces.MemberInput) {
		t.Helper()
		r, m := getInstance(t)
		wsID := types.NewIDV7Random()
		ws := workspacesMocks.NewWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("Name").Return("Test").Maybe()
		ws.On("NullID").Return(types.NewNullIDV7FromIDV7(&wsID)).Maybe()
		ws.On("URL", mock.Anything).Return("https://test.example.com", nil).Maybe()

		in := workspaces.MemberInput{UserID: types.NewIDV7Random()}
		in.Workspace, in.WorkspaceID = ws, wsID
		return r, m, in
	}
	pending := func(m *mocks, in workspaces.MemberInput) {
		m.ws.On("GetMember", mock.Anything, in.WorkspaceID, in.UserID).
			Return(wsPkg.WorkspaceMember{UserID: in.UserID}, nil).Once()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(in.UserID).Maybe()
		usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
		usr.On("TimeZone").Return((*string)(nil)).Maybe()
		usr.On("GetNames", mock.Anything, mock.Anything).Return(usersPkg.Names{}, nil).Maybe()
		m.users.On("Get", mock.Anything, in.UserID).Return(usr, nil).Once()
	}

	t.Run("mails the invitation again", func(t *testing.T) {
		r, m, in := setup(t)
		pending(m, in)
		m.write.ExpectBegin()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		m.ws.On("MarkInvited", mock.Anything, in.WorkspaceID, in.UserID, mock.Anything).Return(nil).Once()
		m.tokens.On("GetValidOneTimeToken", mock.Anything, in.UserID, "activate", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		m.users.On("Get", mock.Anything, in.Session.User, mock.Anything).Return(nil, assert.AnError).Once()
		apollo, archived := projectsMocks.NewProject(t), projectsMocks.NewProject(t)
		apollo.On("ArchivedAt").Return((*time.Time)(nil)).Once()
		apollo.On("Name").Return("Apollo").Once()
		archived.On("ArchivedAt").Return(new(time.Now())).Once()
		m.projects.On("GetUserProjectsInWorkspace", mock.Anything, in.UserID, in.WorkspaceID).
			Return([]projectsPkg.Project{apollo, archived}, nil).Once()
		m.invMailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return len(msg.Data.Lines) == 1 && strings.Contains(msg.Data.Lines[0], "Apollo")
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		resp, err := r.HandlePostInvitation(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, workspaces.InvitationOutput{}, resp.Response)
	})

	t.Run("at most once an hour", func(t *testing.T) {
		r, m, in := setup(t)
		pending(m, in)
		m.write.ExpectBegin()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		next := time.Now().Add(30 * time.Minute)
		m.tooSoon(t, in.WorkspaceID, in.UserID, in.Session.User, next, new("Europe/Paris"), "Europe/Paris")
		m.write.ExpectRollback()

		_, err := r.HandlePostInvitation(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.RateLimit, restErr.Type)
		paris, err := time.LoadLocation("Europe/Paris")
		require.NoError(t, err)
		require.Len(t, restErr.Details, 1)
		assert.Contains(t, restErr.Details[0], next.In(paris).Format("03:04:05pm")+" (Europe/Paris)")
		require.NotNil(t, restErr.Data)
		require.NotNil(t, restErr.Data.RetryIn)
		assert.InDelta(t, 30*60, *restErr.Data.RetryIn, 5)
	})

	t.Run("without mailing, returns the link", func(t *testing.T) {
		r, m, in := setup(t)
		pending(m, in)
		m.write.ExpectBegin()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.tokens.On("GetValidOneTimeToken", mock.Anything, in.UserID, "activate", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		m.write.ExpectCommit()

		resp, err := r.HandlePostInvitation(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(
			t,
			workspaces.InvitationOutput{
				ActivationLink: "https://test.example.com/activate/tok?locale=en_US",
			},
			resp.Response,
		)
	})

	t.Run("a member with a password is a conflict", func(t *testing.T) {
		r, m, in := setup(t)
		m.ws.On("GetMember", mock.Anything, in.WorkspaceID, in.UserID).
			Return(wsPkg.WorkspaceMember{UserID: in.UserID, HasPassword: true}, nil).Once()

		_, err := r.HandlePostInvitation(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("a removed member is a 404", func(t *testing.T) {
		r, m, in := setup(t)
		m.ws.On("GetMember", mock.Anything, in.WorkspaceID, in.UserID).
			Return(wsPkg.WorkspaceMember{UserID: in.UserID, Removed: true}, nil).Once()

		_, err := r.HandlePostInvitation(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}

func Test_Resource_HandlePostAdminInvitation(t *testing.T) {
	setup := func(t *testing.T) (*workspaces.Resources, *mocks, workspaces.AdminInvitationInput) {
		t.Helper()
		r, m := getInstance(t)
		in := workspaces.AdminInvitationInput{WorkspaceID: types.NewIDV7Random(), UserID: types.NewIDV7Random()}
		in.Session.User = types.NewIDV7Random()
		return r, m, in
	}
	expectWorkspace := func(t *testing.T, m *mocks, in workspaces.AdminInvitationInput) {
		t.Helper()
		ws := workspacesMocks.NewWorkspace(t)
		ws.On("ID").Return(in.WorkspaceID).Maybe()
		ws.On("URL", mock.Anything).Return("https://test.example.com", nil).Maybe()
		m.ws.On("Get", mock.Anything, in.WorkspaceID).Return(ws, nil).Once()
	}
	expectPending := func(t *testing.T, m *mocks, in workspaces.AdminInvitationInput) {
		t.Helper()
		m.ws.On("GetMember", mock.Anything, in.WorkspaceID, in.UserID).
			Return(wsPkg.WorkspaceMember{UserID: in.UserID}, nil).Once()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(in.UserID).Maybe()
		usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
		usr.On("TimeZone").Return((*string)(nil)).Maybe()
		m.users.On("Get", mock.Anything, in.UserID).Return(usr, nil).Once()
	}

	t.Run("without mailing, returns the link of the workspace given", func(t *testing.T) {
		r, m, in := setup(t)
		expectWorkspace(t, m, in)
		expectPending(t, m, in)
		m.write.ExpectBegin()
		m.mailing.On("Enabled", mock.Anything).Return(false).Once()
		m.tokens.On("GetValidOneTimeToken", mock.Anything, in.UserID, "activate", mock.Anything).
			Return("tok", time.Now().Add(time.Hour), nil).Once()
		m.write.ExpectCommit()

		resp, err := r.HandlePostAdminInvitation(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, workspaces.InvitationOutput{
			ActivationLink: "https://test.example.com/activate/tok?locale=en_US",
		}, resp.Response)
	})

	t.Run("at most once an hour", func(t *testing.T) {
		r, m, in := setup(t)
		expectWorkspace(t, m, in)
		expectPending(t, m, in)
		m.write.ExpectBegin()
		m.mailing.On("Enabled", mock.Anything).Return(true).Once()
		// Neither the admin nor the workspace has a time zone.
		next := time.Now().Add(30 * time.Minute)
		m.tooSoon(t, in.WorkspaceID, in.UserID, in.Session.User, next, nil, "UTC")
		m.write.ExpectRollback()

		_, err := r.HandlePostAdminInvitation(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.RateLimit, restErr.Type)
		require.Len(t, restErr.Details, 1)
		assert.Contains(t, restErr.Details[0], next.UTC().Format("03:04:05pm")+" (UTC)")
		require.NotNil(t, restErr.Data)
		require.NotNil(t, restErr.Data.RetryIn)
		assert.InDelta(t, 30*60, *restErr.Data.RetryIn, 5)
	})

	t.Run("an unknown workspace is a 404", func(t *testing.T) {
		r, m, in := setup(t)
		m.ws.On("Get", mock.Anything, in.WorkspaceID).Return(nil, wsPkg.ErrNoSuchWorkspace).Once()

		_, err := r.HandlePostAdminInvitation(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
