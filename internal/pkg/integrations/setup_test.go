package integrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// codeKey is the cache key of a setup code.
func codeKey(code string) string {
	sum := sha256.Sum256([]byte(code))
	return "integration_setup:" + hex.EncodeToString(sum[:])
}

// expectCode answers what the setup code "code" stands for.
func (m *mocks) expectCode(t *testing.T, integration, ws types.IDV7) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"integration": integration, "workspace": ws})
	require.NoError(t, err)
	m.cache.On("Get", mock.Anything, codeKey("code"), mock.Anything).
		Run(func(args mock.Arguments) { require.NoError(t, json.Unmarshal(b, args.Get(2))) }).
		Return(nil).Once()
}

func Test_Instance_SetupRedirect(t *testing.T) {
	for name, apiURL := range map[string]string{"public URL": publicURL, "with a trailing slash": publicURL + "/"} {
		t.Run(name, func(t *testing.T) { testSetupRedirect(t, apiURL) })
	}
}

// testSetupRedirect checks the setup redirect, the API reached at apiURL:
// its api_url never ends with a slash.
func testSetupRedirect(t *testing.T, apiURL string) {
	t.Helper()
	ws := types.NewIDV7Random()
	i, m := getInstanceAt(t, apiURL)
	manifest := testManifest()
	manifest.SetupURL = "https://bot.example/setup?tenant=acme"
	r := newRow(ws, manifest)
	m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
	m.workspaces.On("BuildLink", mock.Anything, types.NewNullIDV7FromIDV7(&ws), "/workspace/integrations/"+r.id.String()).
		Return("https://app.example/workspace/integrations/"+r.id.String(), nil).
		Once()
	var key string
	m.cache.On("Set", mock.Anything, mock.Anything, mock.Anything, integrations.SetupCodeLifetime).
		Run(func(args mock.Arguments) { key = args.String(1) }).Return(nil).Once()

	redirect, err := i.SetupRedirect(t.Context(), ws, r.id)
	require.NoError(t, err)
	u, err := url.Parse(redirect)
	require.NoError(t, err)
	assert.Equal(t, "bot.example", u.Host)
	assert.Equal(t, "/setup", u.Path)
	q := u.Query()
	assert.Equal(t, "acme", q.Get("tenant"), "the setup URL's own query stays")
	assert.Equal(t, r.id.String(), q.Get("installation"))
	assert.Equal(t, publicURL, q.Get("api_url"))
	assert.Equal(t, "https://app.example/workspace/integrations/"+r.id.String(), q.Get("return_url"))
	require.NotEmpty(t, q.Get("code"))
	assert.Equal(t, codeKey(q.Get("code")), key, "the cache keeps the code's hash, never the code")
}

func Test_Instance_Exchange(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("credentials, once", func(t *testing.T) {
		i, m := getInstanceAt(t, publicURL+"/")
		r := newRow(ws, testManifest())
		m.expectCode(t, r.id, ws)
		m.expectAvailable(ws)
		m.cache.On("Incr", mock.Anything, codeKey("code")+":used", integrations.SetupCodeLifetime).
			Return(int64(1)).
			Once()
		m.cache.On("Delete", mock.Anything, codeKey("code")).Return().Once()
		m.workspaces.On("Get", mock.Anything, ws).Return(testhelpers.GetTestWorkspace(t), nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectExec("-- name: DeleteIntegrationTokens").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("DELETE", 2))
		var secretHash []byte
		m.write.ExpectQuery("-- name: ActivateIntegration").
			WithArgs(secretArg{&secretHash}, r.id).WillReturnRows(r.rows())
		m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.expectChanged()
		m.write.ExpectCommit()

		c, err := i.Exchange(t.Context(), "code")
		require.NoError(t, err)
		assert.Equal(t, r.id, c.Integration)
		assert.Equal(t, ws, c.Workspace)
		assert.Equal(t, r.bot, c.Bot)
		assert.Equal(t, "test-slug", c.WorkspaceSlug)
		assert.Equal(t, publicURL+"/oauth/test-slug/token", c.TokenURL, "without a double slash")
		assert.Equal(t, testManifest().Scopes, c.Scopes)
		assert.Equal(t, testManifest().Events, c.Events)
		require.NotEmpty(t, c.ClientSecret)
		assert.Equal(t, hash(c.ClientSecret), secretHash, "the secret is kept hashed")
		assert.NotEmpty(t, c.SigningSecret)
		assert.NotEqual(t, c.ClientSecret, c.SigningSecret)
	})

	t.Run("no code", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Exchange(t.Context(), "")
		require.ErrorIs(t, err, integrations.ErrInvalidCode)
	})

	t.Run("an unknown or expired code", func(t *testing.T) {
		i, m := getInstance(t)
		m.cache.On("Get", mock.Anything, codeKey("nope"), mock.Anything).Return(cachestore.ErrNoSuchKey).Once()
		_, err := i.Exchange(t.Context(), "nope")
		require.ErrorIs(t, err, integrations.ErrInvalidCode)
	})

	t.Run("a code used already", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectCode(t, types.NewIDV7Random(), ws)
		m.expectAvailable(ws)
		m.cache.On("Incr", mock.Anything, codeKey("code")+":used", integrations.SetupCodeLifetime).
			Return(int64(2)).
			Once()
		_, err := i.Exchange(t.Context(), "code")
		require.ErrorIs(t, err, integrations.ErrInvalidCode)
	})

	t.Run("integrations off: the code stays usable", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectCode(t, types.NewIDV7Random(), ws)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		_, err := i.Exchange(t.Context(), "code")
		var u *integrations.UnavailableError
		require.ErrorAs(t, err, &u)
		assert.Equal(t, integrations.StoppedByInstance, u.By)
		m.cache.AssertNotCalled(t, "Incr", mock.Anything, mock.Anything, mock.Anything)
		m.cache.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
	})

	t.Run("an integration removed meanwhile", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.expectCode(t, id, ws)
		m.expectAvailable(ws)
		m.cache.On("Incr", mock.Anything, codeKey("code")+":used", integrations.SetupCodeLifetime).
			Return(int64(1)).
			Once()
		m.cache.On("Delete", mock.Anything, codeKey("code")).Return().Once()
		m.workspaces.On("Get", mock.Anything, ws).Return(testhelpers.GetTestWorkspace(t), nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(id, ws).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		m.write.ExpectRollback()
		_, err := i.Exchange(t.Context(), "code")
		require.ErrorIs(t, err, integrations.ErrInvalidCode)
	})
}

// secretArg records a secret hash given to a query.
type secretArg struct {
	got *[]byte
}

// Match implements pgxmock.Argument.
func (a secretArg) Match(v any) bool {
	b, ok := v.([]byte)
	*a.got = b
	return ok && len(b) == sha256.Size
}

func Test_Instance_SigningSecret(t *testing.T) {
	i, _ := getInstance(t)
	a := integrations.Integration{ID: types.NewIDV7Random()}
	b := integrations.Integration{ID: types.NewIDV7Random()}
	first := i.SigningSecret(a)
	assert.Equal(t, first, i.SigningSecret(a), "stable")
	assert.NotEqual(t, i.SigningSecret(a), i.SigningSecret(b), "one per integration")
}

func Test_Instance_IssueToken(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("a token", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		m.write.ExpectExec("-- name: InsertIntegrationToken").
			WithArgs(pgxmock.AnyArg(), r.id, testhelpers.PgxMockTimeInRange{Range: time.Hour + time.Minute}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		tok, err := i.IssueToken(t.Context(), ws, r.id.String(), "secret")
		require.NoError(t, err)
		assert.NotEmpty(t, tok.AccessToken)
		assert.Equal(t, integrations.TokenLifetime, tok.ExpiresIn)
		assert.Equal(t, testManifest().Scopes, tok.Scopes)
	})

	t.Run("not an id", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.IssueToken(t.Context(), ws, "nope", "secret")
		require.ErrorIs(t, err, integrations.ErrInvalidClient)
	})

	t.Run("no secret", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.IssueToken(t.Context(), ws, types.NewIDV7Random().String(), "")
		require.ErrorIs(t, err, integrations.ErrInvalidClient)
	})

	t.Run("unknown in the workspace", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(integrationColumns))
		_, err := i.IssueToken(t.Context(), ws, types.NewIDV7Random().String(), "secret")
		require.ErrorIs(t, err, integrations.ErrInvalidClient)
	})

	for name, edit := range map[string]func(r *row){
		"a wrong secret": func(r *row) { r.secretHash = hash("other") },
		"not set up":     func(r *row) { r.state = "setup_pending" },
		"removed":        func(r *row) { r.removedAt = time.Now() },
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			r := newRow(ws, testManifest())
			edit(&r)
			m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
			_, err := i.IssueToken(t.Context(), ws, r.id.String(), "secret")
			require.ErrorIs(t, err, integrations.ErrInvalidClient)
		})
	}

	t.Run("integrations off", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		m.read.ExpectQuery("-- name: SelectIntegration :one").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		_, err := i.IssueToken(t.Context(), ws, r.id.String(), "secret")
		require.ErrorIs(t, err, integrations.ErrUnavailable)
	})
}

func Test_Instance_Authenticate(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("a valid token", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
		now := time.Now()
		m.read.ExpectQuery("-- name: SelectIntegrationToken").WithArgs(hash("tok")).
			WillReturnRows(pgxmock.NewRows(append(slices.Clone(integrationColumns), "token_expires_at")).AddRow(
				r.id, r.workspace, r.bot, r.manifestURL, r.handle, r.manifest.JSON(), r.manifest.Digest(), nil,
				nil, r.state, r.secretHash, int32(1), nil, nil, nil, now, nil, nil, types.NullIDV7{}, now, nil, now,
				expires,
			))
		m.expectAvailable(ws)
		a, err := i.Authenticate(t.Context(), "tok")
		require.NoError(t, err)
		assert.Equal(t, r.id, a.Integration)
		assert.Equal(t, ws, a.Workspace)
		assert.Equal(t, r.bot, a.Bot)
		assert.Equal(t, testManifest().Scopes, a.Scopes)
		assert.True(t, expires.Equal(a.ExpiresAt))
	})

	t.Run("no token", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Authenticate(t.Context(), "")
		require.ErrorIs(t, err, integrations.ErrInvalidToken)
	})

	t.Run("unknown or expired", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectIntegrationToken").WithArgs(hash("tok")).
			WillReturnRows(pgxmock.NewRows(append(slices.Clone(integrationColumns), "token_expires_at")))
		_, err := i.Authenticate(t.Context(), "tok")
		require.ErrorIs(t, err, integrations.ErrInvalidToken)
	})
}
