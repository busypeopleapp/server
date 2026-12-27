package integrations_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/integrations"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// testIntegration is an integration set up in a workspace.
func testIntegration(ws types.IDV7) module.Integration {
	return module.Integration{
		ID:          types.NewIDV7Random(),
		Workspace:   ws,
		Bot:         types.NewIDV7Random(),
		ManifestURL: "https://bot.example/manifest.json",
		Handle:      "notes-bot",
		Manifest: module.Manifest{
			Name:     "Notes bot",
			SetupURL: "https://bot.example/setup",
			Scopes:   []module.Scope{module.ScopeTasksRead},
			Events:   []module.Event{module.EventTaskCreated},
		},
		ManifestDigest: "digest",
		SetUp:          true,
		LogoHash:       "0123456789abcdef",
		AddedAt:        time.Now(),
	}
}

func Test_Resources_HandleGetIntegrations(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("active integrations", func(t *testing.T) {
		r, m := getInstance(t)
		in := testIntegration(ws)
		pending := testIntegration(ws)
		pending.Pending = &module.Manifest{
			Name:   "Notes bot",
			Scopes: []module.Scope{module.ScopeTasksWrite, module.ScopeChatsRead},
			Events: []module.Event{module.EventTaskCreated, module.EventMessageCreated},
		}
		pending.PendingDigest = "pending"
		notSetUp := testIntegration(ws)
		notSetUp.SetUp = false
		notSetUp.LogoHash = ""
		m.On("List", mock.Anything, ws).Return([]module.Integration{in, pending, notSetUp}, nil).Once()
		m.On("Max", mock.Anything, ws).Return(int64(10), nil).Once()
		m.On("Availability", mock.Anything, ws).Return(nil).Once()
		m.On("Webhooks", mock.Anything, []types.IDV7{in.ID, pending.ID, notSetUp.ID}).
			Return(map[types.IDV7]module.WebhookHealth{}, nil).Once()

		resp, err := r.HandleGetIntegrations(
			t.Context(),
			integrations.ListInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin)},
		)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(integrations.ListOutput)
		require.True(t, ok)
		assert.Equal(t, 3, out.Count)
		assert.Equal(t, int64(10), out.Max)
		require.Len(t, out.List, 3)

		assert.Equal(t, integrations.StateActive, out.List[0].State)
		assert.Nil(t, out.List[0].StoppedBy)
		assert.Equal(t, new(publicURL+"/integrations/"+in.ID.String()+"/logo?v=0123456789abcdef"), out.List[0].LogoURL)
		assert.Equal(t, []string{"tasks:read"}, out.List[0].Scopes)
		assert.Equal(t, []string{"task.created"}, out.List[0].Events)
		assert.Equal(t, "websocket", out.List[0].Delivery)
		assert.Nil(t, out.List[0].Webhook)
		assert.Nil(t, out.List[0].Update)

		assert.Equal(t, integrations.StateUpdatePending, out.List[1].State)
		require.NotNil(t, out.List[1].Update)
		assert.Equal(t, []string{"tasks:write", "chats:read"}, out.List[1].Update.AddedScopes)
		assert.Equal(t, []string{"message.created"}, out.List[1].Update.AddedEvents)
		assert.Equal(t, "pending", out.List[1].Update.ManifestDigest)

		assert.Equal(t, integrations.StateSetupPending, out.List[2].State)
		assert.Nil(t, out.List[2].LogoURL)
	})

	t.Run("stopped by the plan", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("List", mock.Anything, ws).Return([]module.Integration{testIntegration(ws)}, nil).Once()
		m.On("Max", mock.Anything, ws).Return(int64(10), nil).Once()
		m.On("Availability", mock.Anything, ws).
			Return(&module.UnavailableError{By: module.StoppedByPlan}).Once()
		m.On("Webhooks", mock.Anything, mock.Anything).Return(map[types.IDV7]module.WebhookHealth{}, nil).Once()

		resp, err := r.HandleGetIntegrations(
			t.Context(),
			integrations.ListInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin)},
		)
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.ListOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, integrations.StateStopped, out.List[0].State)
		assert.Equal(t, new("plan"), out.List[0].StoppedBy)
	})

	t.Run("failing to read the availability", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("List", mock.Anything, ws).Return([]module.Integration{}, nil).Once()
		m.On("Max", mock.Anything, ws).Return(int64(10), nil).Once()
		m.On("Availability", mock.Anything, ws).Return(errors.New("boom")).Once()

		_, err := r.HandleGetIntegrations(
			t.Context(),
			integrations.ListInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin)},
		)
		require.Error(t, err)
		var restErr *resterrors.Error
		assert.NotErrorAs(t, err, &restErr)
	})
}

func Test_Resources_HandleGetIntegration(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an integration", func(t *testing.T) {
		r, m := getInstance(t)
		in := testIntegration(ws)
		in.Manifest.WebhookURL = "https://bot.example/hook"
		m.On("Get", mock.Anything, ws, in.ID).Return(in, nil).Once()
		m.On("Availability", mock.Anything, ws).Return(nil).Once()
		m.On("Webhooks", mock.Anything, []types.IDV7{in.ID}).
			Return(map[types.IDV7]module.WebhookHealth{in.ID: {State: module.WebhookActive, Pending: 2}}, nil).Once()
		resp, err := r.HandleGetIntegration(t.Context(), integrations.IDInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: in.ID,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.IntegrationOutput)
		require.True(t, ok)
		assert.Equal(t, in.ID, out.ID)
		assert.Equal(t, "Notes bot", out.Name)
		assert.Equal(t, "webhook", out.Delivery)
		assert.Equal(t, integrations.StateActive, out.State)
		require.NotNil(t, out.Webhook)
		assert.Equal(t, "active", out.Webhook.State)
		assert.Equal(t, int64(2), out.Webhook.Pending)
	})

	t.Run("a paused webhook", func(t *testing.T) {
		r, m := getInstance(t)
		in := testIntegration(ws)
		in.Manifest.WebhookURL = "https://bot.example/hook"
		since, paused := time.Now().Add(-25*time.Hour), time.Now().Add(-time.Hour)
		m.On("Get", mock.Anything, ws, in.ID).Return(in, nil).Once()
		m.On("Availability", mock.Anything, ws).Return(nil).Once()
		m.On("Webhooks", mock.Anything, []types.IDV7{in.ID}).Return(map[types.IDV7]module.WebhookHealth{in.ID: {
			State: module.WebhookPaused, FailingSince: &since, PausedAt: &paused, Pending: 12, Dropped: 3,
		}}, nil).Once()
		resp, err := r.HandleGetIntegration(t.Context(), integrations.IDInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: in.ID,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.IntegrationOutput)
		require.True(t, ok)
		assert.Equal(t, integrations.StateWebhooksPaused, out.State)
		require.NotNil(t, out.Webhook)
		assert.Equal(t, "paused", out.Webhook.State)
		assert.Equal(t, &paused, out.Webhook.PausedAt)
		assert.Equal(t, int64(3), out.Webhook.Dropped)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.On("Get", mock.Anything, ws, id).Return(module.Integration{}, module.ErrNoSuchIntegration).Once()
		_, err := r.HandleGetIntegration(t.Context(), integrations.IDInput{
			AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id,
		})
		restErr := assertRESTError(t, err, resterrors.NotFound)
		assert.Equal(t, http.StatusNotFound, restErr.Type.GetStatus())
	})
}

func Test_Resources_HandlePostPreview(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	input := integrations.PreviewInput{
		AuthenticatedWorkspaceAdmin: adminIn(ws, admin),
		ManifestURL:                 "https://bot.example/m",
	}

	t.Run("a manifest", func(t *testing.T) {
		r, m := getInstance(t)
		manifest := testIntegration(ws).Manifest
		m.On("Preview", mock.Anything, ws, "https://bot.example/m").
			Return(module.Preview{Manifest: manifest, Digest: "d"}, nil).Once()
		resp, err := r.HandlePostPreview(t.Context(), input)
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.PreviewOutput)
		require.True(t, ok)
		assert.Equal(t, "Notes bot", out.Name)
		assert.Equal(t, "d", out.ManifestDigest)
		assert.Equal(t, []string{"tasks:read"}, out.Scopes)
		assert.Nil(t, out.Logo)
	})

	t.Run("its logo", func(t *testing.T) {
		r, m := getInstance(t)
		manifest := testIntegration(ws).Manifest
		manifest.LogoURL = "https://bot.example/logo.png"
		m.On("Preview", mock.Anything, ws, "https://bot.example/m").
			Return(module.Preview{Manifest: manifest, Digest: "d", Logo: []byte("PNG")}, nil).Once()
		resp, err := r.HandlePostPreview(t.Context(), input)
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.PreviewOutput)
		require.True(t, ok)
		require.NotNil(t, out.Logo)
		assert.Equal(t, "data:image/png;base64,UE5H", *out.Logo)
		assert.Equal(t, "https://bot.example/logo.png", out.LogoURL)
	})

	t.Run("a manifest from before the listing fields", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Preview", mock.Anything, ws, "https://bot.example/m").
			Return(module.Preview{Manifest: testIntegration(ws).Manifest, Digest: "d"}, nil).Once()
		resp, err := r.HandlePostPreview(t.Context(), input)
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.PreviewOutput)
		require.True(t, ok)
		assert.Equal(t, integrations.ListingOutput{
			Categories:    []string{},
			Screenshots:   []integrations.ScreenshotOutput{},
			DataLocations: []string{},
		}, out.ListingOutput, "null blocks, empty lists")
	})

	t.Run("its listing, in the request's locale", func(t *testing.T) {
		r, m := getInstance(t)
		manifest := testIntegration(ws).Manifest
		manifest.Description = module.LocalizedText{"en_US": "Takes notes", "fr_FR": "Prend des notes"}
		manifest.Summary = module.LocalizedText{"en_US": "Notes"}
		manifest.TermsURL = "https://bot.example/terms"
		manifest.PrivacyURL = "https://bot.example/privacy"
		manifest.License = "MIT"
		manifest.SourceURL = "https://git.example/bot"
		manifest.Publisher = module.Publisher{Name: "Example", Email: "bots@example.com"}
		manifest.Support = module.Support{URL: "https://bot.example/help"}
		manifest.Categories = []module.Category{module.CategoryProductivity}
		manifest.Screenshots = []module.Screenshot{{
			URL: "https://bot.example/1.png", Caption: module.LocalizedText{"en_US": "List", "fr_FR": "Liste"},
		}}
		manifest.Pricing = module.PricingFree
		manifest.DataLocations = []string{"FR"}
		m.On("Preview", mock.Anything, ws, "https://bot.example/m").
			Return(module.Preview{Manifest: manifest, Digest: "d"}, nil).Once()
		resp, err := r.HandlePostPreview(locale.WithID(t.Context(), repository.LocaleFrFR), input)
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.PreviewOutput)
		require.True(t, ok)
		assert.Equal(t, "Prend des notes", out.Description)
		assert.Equal(t, integrations.ListingOutput{
			Summary:       "Notes",
			TermsURL:      "https://bot.example/terms",
			PrivacyURL:    "https://bot.example/privacy",
			License:       new("MIT"),
			SourceURL:     "https://git.example/bot",
			Publisher:     &integrations.PublisherOutput{Name: "Example", Email: "bots@example.com"},
			Support:       &integrations.SupportOutput{URL: "https://bot.example/help"},
			Categories:    []string{"productivity"},
			Screenshots:   []integrations.ScreenshotOutput{{URL: "https://bot.example/1.png", Caption: "Liste"}},
			Pricing:       new("free"),
			DataLocations: []string{"FR"},
		}, out.ListingOutput)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"an invalid manifest": {
			&module.ManifestError{Problems: []string{"name: required", "scopes: at least one"}},
			resterrors.InvalidManifest,
		},
		"an unreachable manifest": {fmt.Errorf("%w: timeout", module.ErrUnreachable), resterrors.ManifestUnreachable},
		"integrations off":        {&module.UnavailableError{By: module.StoppedByWorkspace}, resterrors.IntegrationsOff},
		"too many":                {module.ErrLimit, resterrors.PlanQuota},
		"already added":           {module.ErrAlreadyAdded, resterrors.Conflict},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.On("Preview", mock.Anything, ws, "https://bot.example/m").Return(module.Preview{}, tc.err).Once()
			_, err := r.HandlePostPreview(t.Context(), input)
			restErr := assertRESTError(t, err, tc.want)
			switch tc.want {
			case resterrors.InvalidManifest:
				assert.Equal(t, http.StatusUnprocessableEntity, restErr.Type.GetStatus())
				assert.Equal(t, []string{"name: required", "scopes: at least one"}, restErr.Details)
			case resterrors.IntegrationsOff:
				assert.Equal(t, []string{"workspace"}, restErr.Details)
			default:
			}
		})
	}
}

func Test_Resources_HandlePostIntegration(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()
	input := integrations.AddInput{
		AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ManifestURL: "https://bot.example/m", ManifestDigest: "d",
	}

	t.Run("adds it, with its setup redirect", func(t *testing.T) {
		r, m := getInstance(t)
		in := testIntegration(ws)
		in.SetUp = false
		m.On("Add", mock.Anything, module.AddParams{
			Workspace: ws, ManifestURL: "https://bot.example/m", Digest: "d", Admin: admin,
		}).Return(in, nil).Once()
		m.On("SetupRedirect", mock.Anything, ws, in.ID).Return("https://bot.example/setup?code=c", nil).Once()
		resp, err := r.HandlePostIntegration(t.Context(), input)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(integrations.AddOutput)
		require.True(t, ok)
		assert.Equal(t, "https://bot.example/setup?code=c", out.SetupRedirect)
		assert.Equal(t, in.ID, out.Integration.ID)
		assert.Equal(t, integrations.StateSetupPending, out.Integration.State)
	})

	t.Run("a changed manifest", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Add", mock.Anything, mock.Anything).Return(module.Integration{}, module.ErrManifestChanged).Once()
		_, err := r.HandlePostIntegration(t.Context(), input)
		assertRESTError(t, err, resterrors.ManifestChanged)
	})
}

func Test_Resources_HandleDeleteIntegration(t *testing.T) {
	ws, admin, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := integrations.IDInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id}

	t.Run("removes it", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Remove", mock.Anything, ws, id, admin).Return(nil).Once()
		h, err := r.HandleDeleteIntegration(t.Context(), input)
		require.NoError(t, err)
		assert.Nil(t, h)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Remove", mock.Anything, ws, id, admin).Return(module.ErrNoSuchIntegration).Once()
		_, err := r.HandleDeleteIntegration(t.Context(), input)
		assertRESTError(t, err, resterrors.NotFound)
	})
}

func Test_Resources_HandlePostApprove(t *testing.T) {
	ws, admin, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := integrations.ApproveInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id, ManifestDigest: "d"}

	t.Run("no update waits", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Approve", mock.Anything, ws, id, "d", admin).
			Return(module.Integration{}, module.ErrNoPendingUpdate).
			Once()
		_, err := r.HandlePostApprove(t.Context(), input)
		assertRESTError(t, err, resterrors.Conflict)
	})
}

func Test_Resources_HandlePostExchange(t *testing.T) {
	t.Run("credentials", func(t *testing.T) {
		r, m := getInstance(t)
		c := module.Credentials{
			Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), WorkspaceSlug: "acme",
			Bot: types.NewIDV7Random(), ClientSecret: "cs", SigningSecret: "ss",
			TokenURL: publicURL + "/oauth/acme/token",
			Scopes:   []module.Scope{module.ScopeChatsWrite}, Events: []module.Event{module.EventBotMentioned},
		}
		m.On("Exchange", mock.Anything, "code").Return(c, nil).Once()
		resp, err := r.HandlePostExchange(t.Context(), integrations.ExchangeInput{Code: "code"})
		require.NoError(t, err)
		out, ok := resp.Response.(integrations.CredentialsOutput)
		require.True(t, ok)
		assert.Equal(t, c.Integration, out.InstallationID)
		assert.Equal(t, "cs", out.ClientSecret)
		assert.Equal(t, "ss", out.SigningSecret)
		assert.Equal(t, publicURL, out.APIURL)
		assert.Equal(t, "acme", out.WorkspaceSlug)
		assert.Equal(t, []string{"chats:write"}, out.Scopes)
		assert.Equal(t, []string{"bot.mentioned"}, out.Events)
	})

	t.Run("an invalid code", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Exchange", mock.Anything, "used").Return(module.Credentials{}, module.ErrInvalidCode).Once()
		_, err := r.HandlePostExchange(t.Context(), integrations.ExchangeInput{Code: "used"})
		restErr := assertRESTError(t, err, resterrors.BadRequest)
		assert.Equal(t, http.StatusBadRequest, restErr.Type.GetStatus())
	})

	t.Run("integrations off", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Exchange", mock.Anything, "code").
			Return(module.Credentials{}, &module.UnavailableError{By: module.StoppedByInstance}).Once()
		_, err := r.HandlePostExchange(t.Context(), integrations.ExchangeInput{Code: "code"})
		restErr := assertRESTError(t, err, resterrors.IntegrationsOff)
		assert.Equal(t, http.StatusForbidden, restErr.Type.GetStatus())
		assert.Equal(t, []string{"instance"}, restErr.Details)
	})
}

func Test_Resources_HandleGetLogo(t *testing.T) {
	id := types.NewIDV7Random()
	logo := []byte("png")

	t.Run("the logo, 256 pixels by default", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Logo", mock.Anything, id, 256).Return(logo, "abc", nil).Once()
		resp, err := r.HandleGetLogo(t.Context(), integrations.LogoInput{ID: id})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.ContentType)
		assert.Equal(t, `"abc-256"`, resp.Headers.Get("ETag"))
		assert.Contains(t, resp.Headers.Get("Cache-Control"), "public")
		require.NotNil(t, resp.Body)
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, logo, b)
	})

	for name, header := range map[string]string{
		"the same ETag":     `"abc-64"`,
		"a weak ETag":       `"x", W/"abc-64"`,
		"any copy (a star)": "*",
	} {
		t.Run("not modified for "+name, func(t *testing.T) {
			r, m := getInstance(t)
			m.On("Logo", mock.Anything, id, 64).Return(logo, "abc", nil).Once()
			resp, err := r.HandleGetLogo(t.Context(), integrations.LogoInput{ID: id, Size: 64, IfNoneMatch: header})
			require.NoError(t, err)
			assert.Equal(t, http.StatusNotModified, resp.StatusCode)
			assert.Nil(t, resp.Body)
			assert.Equal(t, `"abc-64"`, resp.Headers.Get("ETag"))
		})
	}

	t.Run("another ETag", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Logo", mock.Anything, id, 128).Return(logo, "abc", nil).Once()
		resp, err := r.HandleGetLogo(t.Context(), integrations.LogoInput{ID: id, Size: 128, IfNoneMatch: `"abc-64"`})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("no logo", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Logo", mock.Anything, id, 256).Return(nil, "", module.ErrNoSuchIntegration).Once()
		_, err := r.HandleGetLogo(
			t.Context(),
			integrations.LogoInput{MaybeAuthenticatedUser: auth.MaybeAuthenticatedUser{}, ID: id},
		)
		assertRESTError(t, err, resterrors.NotFound)
	})
}

func Test_Resources_HandleGetScopes(t *testing.T) {
	r, _ := getInstance(t)
	resp, err := r.HandleGetScopes(
		t.Context(),
		integrations.ScopesInput{AuthenticatedWorkspaceUser: workspace.AuthenticatedWorkspaceUser{}},
	)
	require.NoError(t, err)
	out, ok := resp.Response.(integrations.ScopesListOutput)
	require.True(t, ok)
	require.Len(t, out.List, len(module.Scopes))
	for n, s := range module.Scopes {
		assert.Equal(t, string(s), out.List[n].Scope)
		assert.NotEmpty(t, out.List[n].Description)
		assert.NotEqual(t, string(s), out.List[n].Description, "every scope is described")
	}
}

func Test_Resources_HandlePostSettings(t *testing.T) {
	ws, admin, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := integrations.IDInput{AuthenticatedWorkspaceAdmin: adminIn(ws, admin), ID: id}

	r, m := getInstance(t)
	m.On("SettingsRedirect", mock.Anything, ws, id, admin).Return("https://bot.example/settings?code=c", nil).Once()
	resp, err := r.HandlePostSettings(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, integrations.SettingsRedirectOutput{SettingsRedirect: "https://bot.example/settings?code=c"},
		resp.Response)

	for _, tc := range []struct {
		err  error
		want resterrors.ErrorType
	}{
		{module.ErrNoSuchIntegration, resterrors.NotFound},
		{module.ErrNoSettings, resterrors.Conflict},
		{module.ErrNotSetUp, resterrors.Conflict},
		{&module.UnavailableError{By: module.StoppedByPlan}, resterrors.IntegrationsOff},
	} {
		m.On("SettingsRedirect", mock.Anything, ws, id, admin).Return("", tc.err).Once()
		_, err = r.HandlePostSettings(t.Context(), in)
		assertRESTError(t, err, tc.want)
	}
}

func Test_Resources_HandlePostSettingsExchange(t *testing.T) {
	access := module.Access{Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random()}
	ctx := module.WithAccess(t.Context(), access)
	in := integrations.SettingsExchangeInput{Code: "code"}
	user := types.NewIDV7Random()

	r, m := getInstance(t)
	m.On("ExchangeSettings", mock.Anything, access, "code").Return(module.SettingsAdmin{
		User: user, Name: "Alice Martin", Locale: "fr_FR", TimeZone: "Europe/Paris", ReturnURL: "https://app.example/i",
	}, nil).Once()
	resp, err := r.HandlePostSettingsExchange(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, integrations.SettingsAdminOutput{
		UserID: user, Name: "Alice Martin", EffectiveLocale: "fr_FR", EffectiveTimeZone: "Europe/Paris",
		ReturnURL: "https://app.example/i",
	}, resp.Response)

	m.On("ExchangeSettings", mock.Anything, access, "code").Return(module.SettingsAdmin{}, module.ErrInvalidCode).Once()
	_, err = r.HandlePostSettingsExchange(ctx, in)
	assertRESTError(t, err, resterrors.BadRequest)

	_, err = r.HandlePostSettingsExchange(t.Context(), in)
	assertRESTError(t, err, resterrors.Forbidden)
}

func Test_Resources_CanOpenSettings(t *testing.T) {
	ws := types.NewIDV7Random()
	for name, tc := range map[string]struct {
		edit func(in *module.Integration)
		off  error
		want bool
	}{
		"set up, with settings": {want: true},
		"no settings_url":       {edit: func(in *module.Integration) { in.Manifest.SettingsURL = "" }},
		"not set up":            {edit: func(in *module.Integration) { in.SetUp = false }},
		"integrations off":      {off: &module.UnavailableError{By: module.StoppedByWorkspace}},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			in := testIntegration(ws)
			in.SetUp, in.Manifest.SettingsURL = true, "https://bot.example/settings"
			if tc.edit != nil {
				tc.edit(&in)
			}
			m.On("Get", mock.Anything, ws, in.ID).Return(in, nil).Once()
			m.On("Availability", mock.Anything, ws).Return(tc.off).Once()
			m.On("Webhooks", mock.Anything, mock.Anything).Return(nil, nil).Once()
			resp, err := r.HandleGetIntegration(t.Context(), integrations.IDInput{
				AuthenticatedWorkspaceAdmin: adminIn(ws, types.NewIDV7Random()), ID: in.ID,
			})
			require.NoError(t, err)
			out, ok := resp.Response.(integrations.IntegrationOutput)
			require.True(t, ok)
			assert.Equal(t, tc.want, out.CanOpenSettings)
			assert.Equal(t, in.Manifest.SettingsURL, out.SettingsURL)
		})
	}
}
