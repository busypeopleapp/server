package workspaces_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func Test_Resource_RefuseBot(t *testing.T) {
	expectBot := func(t *testing.T, m *mocks, user types.IDV7) {
		t.Helper()
		bot := usersMocks.NewUser(t)
		bot.On("Bot").Return(true).Once()
		m.users.On("Get", mock.Anything, user).Return(bot, nil).Once()
	}
	assertManaged := func(t *testing.T, err error) {
		t.Helper()
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.ManagedByIntegration, restErr.Type)
		assert.Equal(t, http.StatusConflict, restErr.Type.GetStatus())
	}

	t.Run("a bot cannot be removed as a member", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		bot := types.NewIDV7Random()
		expectBot(t, m, bot)

		in := workspaces.MemberInput{UserID: bot}
		in.Workspace, in.WorkspaceID = ws, ws.ID()

		_, err := r.HandleDeleteMember(t.Context(), in)
		assertManaged(t, err)
	})

	t.Run("a bot cannot be made an admin", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		bot := types.NewIDV7Random()
		expectBot(t, m, bot)

		in := workspaces.MemberInput{UserID: bot, Workspace: ws, WorkspaceID: ws.ID()}

		_, err := r.HandlePutAdmin(t.Context(), in)
		assertManaged(t, err)
	})
}

func Test_Resource_HandleGetMember_Bot(t *testing.T) {
	r, m := getInstance(t)
	wsID, bot, integration, adder := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	addedAt := time.Now().UTC()

	m.ws.On("GetMember", mock.Anything, wsID, bot).Return(wsPkg.WorkspaceMember{
		UserID: bot, Email: "bot@example.invalid", FirstName: "Helper", Bot: true, HasPassword: true, Active: true,
	}, nil).Once()
	m.integrations.On("Bots", mock.Anything, wsID, []types.IDV7{bot}).
		Return(map[types.IDV7]integrations.Integration{bot: {
			ID:        integration,
			Workspace: wsID,
			Bot:       bot,
			Handle:    "helper",
			Manifest: integrations.Manifest{
				Summary:     integrations.LocalizedText{"en_US": "Helper"},
				Description: integrations.LocalizedText{"en_US": "Helps", "fr_FR": "Aide"},
				HomepageURL: "https://helper.example.com",
				TermsURL:    "https://helper.example.com/terms",
				PrivacyURL:  "https://helper.example.com/privacy",
				Publisher:   integrations.Publisher{Name: "Helper Inc", Email: "dev@helper.example.com"},
				Support:     integrations.Support{Email: "help@helper.example.com"},
				Scopes:      []integrations.Scope{integrations.ScopeChatsWrite},
				Events:      []integrations.Event{integrations.EventBotMentioned},
				DirectChats: integrations.DirectChatsReadOnly,
			},
			SetUp:    true,
			LogoHash: "abc123",
			AddedBy:  new(adder),
			AddedAt:  addedAt,
		}}, nil).
		Once()
	m.integrations.On("Availability", mock.Anything, wsID).Return(nil).Once()

	resp, err := r.HandleGetMember(t.Context(), workspaces.GetMemberInput{UserID: bot, WorkspaceID: wsID})
	require.NoError(t, err)
	out, ok := resp.Response.(workspaces.WorkspaceMemberOutput)
	require.True(t, ok)

	assert.Equal(t, workspaces.KindBot, out.Kind)
	assert.Empty(t, out.Email)
	assert.Equal(t, &workspaces.MemberBotOutput{
		Integration:         integration,
		Handle:              "helper",
		Summary:             "Helper",
		Description:         "Helps",
		HomepageURL:         "https://helper.example.com",
		TermsURL:            "https://helper.example.com/terms",
		PrivacyURL:          "https://helper.example.com/privacy",
		DirectChatsReadOnly: true,
		Publisher:           &workspaces.MemberBotPublisherOutput{Name: "Helper Inc"},
		Support:             &workspaces.MemberBotSupportOutput{Email: "help@helper.example.com"},
		LogoURL:             new("https://api.example.com/integrations/" + integration.String() + "/logo?v=abc123"),
		AddedBy:             new(adder),
		AddedAt:             addedAt,
		CanMessage:          true,
		Mentionable:         true,
	}, out.Bot)
}
