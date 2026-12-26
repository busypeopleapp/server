package invitations_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	invMocks "busypeople.tech/server/testhelpers/mocks/internals/invitations"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Instance_Invite(t *testing.T) {
	type mocks struct {
		auth     *invMocks.Auth
		mailing  *invMocks.Mailing
		users    *invMocks.Users
		settings *invMocks.WorkspaceSettings
		hours    *invMocks.WorkHours
	}
	setup := func(t *testing.T, mail bool) (*invitations.Instance, mocks, invitations.Params) {
		t.Helper()
		m := mocks{
			auth: invMocks.NewAuth(t), mailing: invMocks.NewMailing(t),
			users: invMocks.NewUsers(t), settings: invMocks.NewWorkspaceSettings(t),
			hours: invMocks.NewWorkHours(t),
		}
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		ws := wsMocks.NewWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("Name").Return("Acme").Maybe()
		ws.On("NullID").Return(types.NewNullIDV7FromIDV7(&wsID)).Maybe()
		ws.On("URL", mock.Anything).Return("https://acme.example.com", nil).Maybe()
		usr := usersMocks.NewUser(t)
		usr.On("ID").Return(userID).Maybe()
		usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
		usr.On("TimeZone").Return((*string)(nil)).Maybe()
		if mail {
			paris, err := time.LoadLocation("Europe/Paris")
			require.NoError(t, err)
			m.hours.On("LocationOr", mock.Anything, wsID, (*string)(nil), new("Europe/Paris")).Return(paris, nil).Once()
		}
		usr.On("GetNames", mock.Anything, mock.Anything).Return(users.Names{}, nil).Maybe()
		return invitations.New(m.auth, m.mailing, m.users, m.settings, m.hours), m, invitations.Params{
			Workspace: ws, User: usr, Inviter: types.NewIDV7Random(), Mail: mail,
		}
	}
	expectToken := func(m mocks, p invitations.Params, err error) {
		m.auth.On("GetValidOneTimeToken", mock.Anything, p.User.ID(), "activate", mock.Anything).
			Return("tok", time.Date(2026, time.December, 23, 20, 19, 0, 0, time.UTC), err).Once()
	}
	expectInviter := func(t *testing.T, m mocks, p invitations.Params, nicknames bool, err error) {
		t.Helper()
		inviter := usersMocks.NewUser(t)
		inviter.On("Email").Return("lea@example.com").Maybe()
		inviter.On("TimeZone").Return(new("Europe/Paris")).Once()
		inviter.On("GetNames", mock.Anything, mock.Anything, mock.Anything).Return(users.Names{
			FirstName: new("Léa"), LastName: new("Martin"), NickName: new("Lee"),
		}, err).Once()
		m.users.On("Get", mock.Anything, p.Inviter, mock.Anything).Return(inviter, nil).Once()
		if err == nil {
			m.settings.On("Bool", mock.Anything, p.Workspace.ID(), workspacesettings.UseNicknames).
				Return(nicknames, nil).Once()
		}
	}

	t.Run("mails the invitation, from the inviter's name", func(t *testing.T) {
		i, m, p := setup(t, true)
		expectToken(m, p, nil)
		expectInviter(t, m, p, false, nil)
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Data.Layout == mailing.LayoutPass && msg.Data.Facts[0].Value == "Léa Martin" &&
				msg.Data.Facts[1].Value == "12/23/2026 9:19pm (Europe/Paris)"
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()

		link, err := i.Invite(t.Context(), p, nil)
		require.NoError(t, err)
		assert.Empty(t, link, "the link is mailed")
	})

	t.Run("an inviter without readable names is their email", func(t *testing.T) {
		i, m, p := setup(t, true)
		expectToken(m, p, nil)
		expectInviter(t, m, p, false, assert.AnError)
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			return msg.Data.Facts[0].Value == "lea@example.com"
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()

		_, err := i.Invite(t.Context(), p, nil)
		require.NoError(t, err)
	})

	t.Run("without mail, returns the link", func(t *testing.T) {
		i, m, p := setup(t, false)
		expectToken(m, p, nil)

		link, err := i.Invite(t.Context(), p, nil)
		require.NoError(t, err)
		assert.Equal(t, "https://acme.example.com/activate/tok?locale=en_US", link)
	})

	t.Run("failures are returned", func(t *testing.T) {
		i, m, p := setup(t, false)
		expectToken(m, p, assert.AnError)
		_, err := i.Invite(t.Context(), p, nil)
		require.ErrorIs(t, err, assert.AnError)

		i, m, p = setup(t, true)
		expectToken(m, p, nil)
		expectInviter(t, m, p, true, nil)
		m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
			Return(types.IDV7{}, assert.AnError).Once()
		_, err = i.Invite(t.Context(), p, nil)
		require.ErrorIs(t, err, assert.AnError)
	})
}
