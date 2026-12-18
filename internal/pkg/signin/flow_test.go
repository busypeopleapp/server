package signin_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func TestInstance_Start(t *testing.T) {
	t.Run("sends the browser to the provider with state, nonce and PKCE", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Return: "/projects"})
		assert.NotEmpty(t, s.Cookie)
		assert.Equal(t, "value", s.query.Get("client_id"))
		assert.Equal(t, apiURL+"/auth/google/callback", s.query.Get("redirect_uri"))
		assert.NotEmpty(t, s.query.Get("state"))
		assert.NotEmpty(t, s.query.Get("nonce"))
		assert.Equal(t, "S256", s.query.Get("code_challenge_method"))
	})

	t.Run("a provider the workspace does not offer goes back with method_not_allowed", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, signin.SettingsCategory, signin.SettingMethod(signin.ProviderGitHub)).
			Return(false, nil).Maybe()

		_, err := i.Start(t.Context(), signin.StartParams{Provider: signin.ProviderGitHub, Workspace: m.ws.String()})
		flowErr, ok := errors.AsType[*signin.FlowError](err)
		require.True(t, ok)
		u, err := url.Parse(flowErr.Redirect())
		require.NoError(t, err)
		assert.Equal(t, signin.ErrorMethodNotAllowed, u.Query().Get("error"))
	})

	t.Run("a provider switched on without credentials is not offered", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, signin.SettingsCategory, signin.SettingMethod(signin.ProviderGoogle)).
			Return(true, nil).Maybe()
		m.settings.On("GetString", mock.Anything, signin.SettingsCategory, mock.Anything).Return("", nil).Maybe()

		on, err := i.Allowed(t.Context(), m.ws, signin.ProviderGoogle)
		require.NoError(t, err)
		assert.False(t, on)
	})

	t.Run("an unknown workspace has nowhere to go back to", func(t *testing.T) {
		i, m := getInstance(t)
		other := types.NewIDV7Random()
		m.workspaces.On("Get", mock.Anything, other).Return(nil, workspaces.ErrNoSuchWorkspace).Once()

		for _, ws := range []string{"nope", other.String()} {
			_, err := i.Start(t.Context(), signin.StartParams{Provider: signin.ProviderGoogle, Workspace: ws})
			flowErr, ok := errors.AsType[*signin.FlowError](err)
			require.True(t, ok)
			assert.Empty(t, flowErr.Redirect())
		}
	})
}

func TestInstance_SignIn(t *testing.T) {
	t.Run("a first sign-in with a verified email links the identity and opens the session", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := account(t, m, true)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Return: "/projects"})
		expectNoIdentity(m, signin.ProviderGoogle, "g-1")
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{
			"sub": "g-1", "email": "Foo@Bar.com", "email_verified": true,
		})
		require.NotEmpty(t, got.Get("code"), got.Encode())
		assert.Equal(t, "/projects", got.Get("return"))
		assert.Equal(t, signin.IntentSignIn, got.Get("intent"))
		assert.NotEmpty(t, m.idp.TokenForm().Get("code_verifier"))

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), signin.ProviderGoogle, "g-1", "foo@bar.com", types.NullIDV7{}, db.NullString("")).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				signin.ProviderGoogle, "g-1", types.NullIDV7{}, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")),
			)
		m.write.ExpectCommit()

		signed, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.NoError(t, err)
		assert.Equal(t, usr.ID(), signed.User.ID())
		assert.Equal(t, signin.ProviderGoogle, signed.Provider)
		assert.False(t, signed.MFA)

		_, err = i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a linked identity is found by its subject, whatever its email", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := account(t, m, false)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1", "email": "new@else.com"})
		require.NotEmpty(t, got.Get("code"), got.Encode())

		m.write.ExpectBegin()
		id := expectIdentity(m.write, signin.ProviderGoogle, "g-1", usr.ID())
		m.write.ExpectExec("-- name: UseAuthIdentity").WithArgs("new@else.com", db.NullString(""), id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		_, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.NoError(t, err)
	})

	t.Run("a code works only in its workspace", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := account(t, m, false)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})

		other := types.NewIDV7Random()
		_, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&other))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	for name, tc := range map[string]struct {
		claims map[string]any
		known  bool
		want   string
	}{
		"an unverified email links nothing": {
			claims: map[string]any{"sub": "g-1", "email": "foo@bar.com", "email_verified": false},
			want:   signin.ErrorEmailNotVerified,
		},
		"a verified email of no account": {
			claims: map[string]any{"sub": "g-1", "email": "nobody@bar.com", "email_verified": true},
			known:  true,
			want:   signin.ErrorUnknownAccount,
		},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			offer(m, signin.ProviderGoogle)
			if tc.known {
				m.users.On("GetByEmail", mock.Anything, "nobody@bar.com").Return(nil, users.ErrNoSuchUser).Once()
			}

			s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
			expectNoIdentity(m, signin.ProviderGoogle, "g-1")
			got := callback(t, i, m, signin.ProviderGoogle, s, tc.claims)
			assert.Equal(t, tc.want, got.Get("error"))
			assert.Empty(t, got.Get("code"))
		})
	}

	t.Run("an invited account not activated yet does not sign in, and is told so", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := inactiveUser(t, m)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})
		assert.Equal(t, signin.ErrorAccountNotActivated, got.Get("error"))
	})

	t.Run("an email outside the workspace's domains is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("EmailAllowed", mock.Anything, mock.Anything, "foo@bar.com").Return(false, nil).Once()
		offer(m, signin.ProviderGoogle)
		usr := account(t, m, false)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})
		assert.Equal(t, signin.ErrorEmailDomainNotAllowed, got.Get("error"))
	})

	t.Run("an invitation is activated by a sign-in with its email", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := inactiveUser(t, m)
		m.users.On("GetByEmail", mock.Anything, "foo@bar.com").Return(usr, nil).Once()
		m.auth.On("ParseOneTimeToken", mock.Anything, "invite", mails.ActivateOTTUsage, false).Return(usr, nil).Once()

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Intent: signin.IntentActivate,
			Activation: "invite"})
		expectNoIdentity(m, signin.ProviderGoogle, "g-1")
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{
			"sub": "g-1", "email": "foo@bar.com", "email_verified": true,
		})
		require.NotEmpty(t, got.Get("code"), got.Encode())
		assert.Equal(t, signin.IntentActivate, got.Get("intent"))

		active := testhelpers.GetTestUser(t, usr.ID())
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), signin.ProviderGoogle, "g-1", "foo@bar.com", types.NullIDV7{}, db.NullString("")).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				signin.ProviderGoogle, "g-1", types.NullIDV7{}, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")),
			)
		m.auth.On("ParseOneTimeToken", mock.Anything, "invite", mails.ActivateOTTUsage, true, mock.Anything).
			Return(usr, nil).Once()
		m.users.On("Update", mock.Anything, m.auth, usr.ID(), mock.MatchedBy(func(p users.UpdateParams) bool {
			return p.Active != nil && *p.Active && p.Password == nil
		}), mock.Anything).Return(active, nil).Once()
		m.write.ExpectCommit()

		signed, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.NoError(t, err)
		assert.True(t, signed.User.Active())
	})

	t.Run("an invitation of another account is refused", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := account(t, m, false)
		m.auth.On("ParseOneTimeToken", mock.Anything, "invite", mails.ActivateOTTUsage, false).
			Return(testhelpers.GetTestUser(t, types.NewIDV7Random()), nil).Once()

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Intent: signin.IntentActivate,
			Activation: "invite"})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})
		assert.Equal(t, signin.ErrorWrongAccount, got.Get("error"))
	})
}

func TestInstance_Callback(t *testing.T) {
	t.Run("another browser's answer goes back with state_expired", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		_, err := i.Callback(t.Context(), signin.ProviderGoogle, signin.CallbackParams{
			State: s.query.Get("state"), Code: "provider-code", Cookie: "other",
		})
		flowErr, ok := errors.AsType[*signin.FlowError](err)
		require.True(t, ok)
		assert.Contains(t, flowErr.Redirect(), "error="+signin.ErrorStateExpired)
	})

	t.Run("a state works once", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		redirect, err := i.Callback(t.Context(), signin.ProviderGoogle, signin.CallbackParams{
			State: s.query.Get("state"), Error: "access_denied", Cookie: s.Cookie,
		})
		require.NoError(t, err)
		u, err := url.Parse(redirect)
		require.NoError(t, err)
		assert.Equal(t, signin.ErrorAccessDenied, u.Query().Get("error"))

		_, err = i.Callback(t.Context(), signin.ProviderGoogle, signin.CallbackParams{
			State: s.query.Get("state"), Code: "provider-code", Cookie: s.Cookie,
		})
		flowErr, ok := errors.AsType[*signin.FlowError](err)
		require.True(t, ok)
		assert.Equal(t, signin.ErrorStateExpired, flowErr.Code)
		assert.Empty(t, flowErr.Redirect())
	})

	t.Run("an ID token for another sign-in (nonce) is refused", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		m.idp.SetClaims(map[string]any{"sub": "g-1", "nonce": "another"})
		redirect, err := i.Callback(t.Context(), signin.ProviderGoogle, signin.CallbackParams{
			State: s.query.Get("state"), Code: "provider-code", Cookie: s.Cookie,
		})
		require.NoError(t, err)
		assert.Contains(t, redirect, "error="+signin.ErrorProviderError)
	})

	t.Run("an ID token without nonce is refused", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle})
		m.idp.SetClaims(map[string]any{"sub": "g-1"})
		redirect, err := i.Callback(t.Context(), signin.ProviderGoogle, signin.CallbackParams{
			State: s.query.Get("state"), Code: "provider-code", Cookie: s.Cookie,
		})
		require.NoError(t, err)
		assert.Contains(t, redirect, "error="+signin.ErrorProviderError)
	})

	t.Run("LinkedIn signs in without nonce, but not with another one", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderLinkedIn)
		usr := account(t, m, false)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderLinkedIn})
		expectIdentity(m.read, signin.ProviderLinkedIn, "li-1", usr.ID())
		m.idp.SetClaims(map[string]any{"sub": "li-1"})
		redirect, err := i.Callback(t.Context(), signin.ProviderLinkedIn, signin.CallbackParams{
			State: s.query.Get("state"), Code: "provider-code", Cookie: s.Cookie,
		})
		require.NoError(t, err)
		u, err := url.Parse(redirect)
		require.NoError(t, err)
		assert.Empty(t, u.Query().Get("error"))
		assert.NotEmpty(t, u.Query().Get("code"))

		s = start(t, i, m, signin.StartParams{Provider: signin.ProviderLinkedIn})
		m.idp.SetClaims(map[string]any{"sub": "li-1", "nonce": "another"})
		redirect, err = i.Callback(t.Context(), signin.ProviderLinkedIn, signin.CallbackParams{
			State: s.query.Get("state"), Code: "provider-code", Cookie: s.Cookie,
		})
		require.NoError(t, err)
		assert.Contains(t, redirect, "error="+signin.ErrorProviderError)
	})

	t.Run("a return path to another site is dropped", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := account(t, m, false)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Return: "//evil.example.com/x"})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})
		assert.Empty(t, got.Get("return"))
		assert.NotEmpty(t, got.Get("code"))
	})
}

func TestInstance_Providers(t *testing.T) {
	t.Run("Microsoft links by email only when the domain owner verified it, and passes its MFA", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderMicrosoft)
		tid := "tenant-1"
		issuer := m.idp.Server.URL + "/" + tid + "/v2.0"

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderMicrosoft})
		expectNoIdentity(m, signin.ProviderMicrosoft, "ms-1")
		got := callback(t, i, m, signin.ProviderMicrosoft, s, map[string]any{
			"sub": "ms-1", "email": "foo@bar.com", "email_verified": true, "tid": tid, "iss": issuer,
		})
		assert.Equal(t, signin.ErrorEmailNotVerified, got.Get("error"))

		usr := account(t, m, true)
		s = start(t, i, m, signin.StartParams{Provider: signin.ProviderMicrosoft})
		expectNoIdentity(m, signin.ProviderMicrosoft, "ms-1")
		got = callback(t, i, m, signin.ProviderMicrosoft, s, map[string]any{
			"sub":      "ms-1",
			"email":    "foo@bar.com",
			"xms_edov": true,
			"tid":      tid,
			"iss":      issuer,
			"amr":      []string{"pwd", "mfa"},
		})
		require.NotEmpty(t, got.Get("code"), got.Encode())

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), signin.ProviderMicrosoft, "ms-1", "foo@bar.com", types.NullIDV7{}, db.NullString("")).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				signin.ProviderMicrosoft, "ms-1", types.NullIDV7{}, "foo@bar.com", time.Now(), db.FromTimePTR(nil), db.NullString("")),
			)
		m.write.ExpectCommit()
		signed, err := i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.NoError(t, err)
		assert.True(t, signed.MFA)
	})

	t.Run("Microsoft refuses a token whose issuer is not its tenant's", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderMicrosoft)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderMicrosoft})
		got := callback(t, i, m, signin.ProviderMicrosoft, s, map[string]any{
			"sub": "ms-1", "tid": "tenant-1", "iss": m.idp.Server.URL + "/tenant-2/v2.0",
		})
		assert.Equal(t, signin.ErrorProviderError, got.Get("error"))
	})

	t.Run("Apple signs its client secret, takes no PKCE and passes its MFA", func(t *testing.T) {
		i, m := getInstance(t)
		key, pemKey := appleKey(t)
		m.settings.On("GetString", mock.Anything, signin.SettingsCategory, settings.Key("apple.private_key")).
			Return(pemKey, nil).Maybe()
		offer(m, signin.ProviderApple)
		usr := account(t, m, false)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderApple})
		assert.Equal(t, "form_post", s.query.Get("response_mode"))
		assert.Empty(t, s.query.Get("code_challenge"))
		expectIdentity(m.read, signin.ProviderApple, "a-1", usr.ID())
		got := callback(t, i, m, signin.ProviderApple, s, map[string]any{"sub": "a-1", "email_verified": "true"})
		require.NotEmpty(t, got.Get("code"), got.Encode())

		form := m.idp.TokenForm()
		assert.Empty(t, form.Get("code_verifier"))
		secret, err := jwt.Parse(
			form.Get("client_secret"),
			func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
			jwt.WithValidMethods([]string{"ES256"}),
		)
		require.NoError(t, err)
		assert.Equal(t, "value", secret.Header["kid"])
	})

	t.Run("Apple's private relay addresses match no account", func(t *testing.T) {
		i, m := getInstance(t)
		_, pemKey := appleKey(t)
		m.settings.On("GetString", mock.Anything, signin.SettingsCategory, settings.Key("apple.private_key")).
			Return(pemKey, nil).Maybe()
		offer(m, signin.ProviderApple)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderApple})
		expectNoIdentity(m, signin.ProviderApple, "a-1")
		got := callback(t, i, m, signin.ProviderApple, s, map[string]any{
			"sub": "a-1", "email": "x1@privaterelay.appleid.com", "email_verified": true,
		})
		assert.Equal(t, signin.ErrorEmailNotVerified, got.Get("error"))
	})

	t.Run("GitHub trusts the primary email when verified", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGitHub)
		account(t, m, true)
		m.idp.SetGitHub(map[string]any{"id": 42, "login": "foo"}, []map[string]any{
			{"email": "other@bar.com", "primary": false, "verified": true},
			{"email": "foo@bar.com", "primary": true, "verified": true},
		})

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGitHub})
		expectNoIdentity(m, signin.ProviderGitHub, "42")
		got := callback(t, i, m, signin.ProviderGitHub, s, nil)
		require.NotEmpty(t, got.Get("code"), got.Encode())
	})
}

func TestInstance_Ticket(t *testing.T) {
	t.Run("links an identity to the signed-in user, once", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := testhelpers.GetTestUser(t)

		link, err := i.Ticket(t.Context(), usr.ID(), m.ws, signin.ProviderGoogle, signin.IntentLink, "/settings")
		require.NoError(t, err)
		u, err := url.Parse(link)
		require.NoError(t, err)
		assert.Equal(t, apiURL+"/auth/google/start", u.Scheme+"://"+u.Host+u.Path)

		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Ticket: u.Query().Get("ticket")})
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		expectNoIdentity(m, signin.ProviderGoogle, "g-9")
		m.write.ExpectQuery("-- name: InsertAuthIdentity").
			WithArgs(usr.ID(), signin.ProviderGoogle, "g-9", "x@else.com", types.NullIDV7{}, db.NullString("")).
			WillReturnRows(pgxmock.NewRows(identityColumns).AddRow(types.NewIDV7Random(), usr.ID(),
				signin.ProviderGoogle, "g-9", types.NullIDV7{}, "x@else.com", time.Now(), db.FromTimePTR(nil), db.NullString("")),
			)
		sent := expectMail(m, usr.ID(), "sign_in_method_linked")
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-9", "email": "x@else.com"})
		assert.Equal(t, "You can now sign in with Google.", sent().Data.Lead)
		assert.Equal(t, signin.IntentLink, got.Get("intent"))
		assert.Equal(t, "/settings", got.Get("return"))
		assert.Empty(t, got.Get("error"))
		assert.Empty(t, got.Get("code"))

		_, err = i.Start(
			t.Context(),
			signin.StartParams{Provider: signin.ProviderGoogle, Ticket: u.Query().Get("ticket")},
		)
		require.Error(t, err)
	})

	t.Run("an identity of another account is not linked", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := testhelpers.GetTestUser(t)

		link, err := i.Ticket(t.Context(), usr.ID(), m.ws, signin.ProviderGoogle, signin.IntentLink, "")
		require.NoError(t, err)
		u, _ := url.Parse(link)
		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Ticket: u.Query().Get("ticket")})
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		expectIdentity(m.read, signin.ProviderGoogle, "g-9", types.NewIDV7Random())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-9"})
		assert.Equal(t, signin.ErrorIdentityTaken, got.Get("error"))
	})

	t.Run("a re-authentication with the user's identity gives a code for them only", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := testhelpers.GetTestUser(t)

		link, err := i.Ticket(t.Context(), usr.ID(), m.ws, signin.ProviderGoogle, signin.IntentReauth, "")
		require.NoError(t, err)
		u, _ := url.Parse(link)
		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Ticket: u.Query().Get("ticket")})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})
		require.NotEmpty(t, got.Get("code"), got.Encode())

		_, err = i.TradeSignIn(t.Context(), got.Get("code"), types.NewNullIDV7FromIDV7(&m.ws))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a re-authentication code is traded by its user", func(t *testing.T) {
		i, m := getInstance(t)
		offer(m, signin.ProviderGoogle)
		usr := testhelpers.GetTestUser(t)

		link, err := i.Ticket(t.Context(), usr.ID(), m.ws, signin.ProviderGoogle, signin.IntentReauth, "")
		require.NoError(t, err)
		u, _ := url.Parse(link)
		s := start(t, i, m, signin.StartParams{Provider: signin.ProviderGoogle, Ticket: u.Query().Get("ticket")})
		expectIdentity(m.read, signin.ProviderGoogle, "g-1", usr.ID())
		got := callback(t, i, m, signin.ProviderGoogle, s, map[string]any{"sub": "g-1"})

		id := expectIdentity(m.write, signin.ProviderGoogle, "g-1", usr.ID())
		m.write.ExpectExec("-- name: UseAuthIdentity").WithArgs("old@bar.com", db.NullString(""), id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		_, err = i.TradeReauth(t.Context(), got.Get("code"), usr.ID())
		require.NoError(t, err)
	})

	t.Run("a provider the workspace does not offer has no ticket", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, signin.SettingsCategory, mock.Anything).Return(false, nil).Maybe()

		_, err := i.Ticket(t.Context(), types.NewIDV7Random(), m.ws, signin.ProviderGoogle, signin.IntentLink, "")
		require.ErrorIs(t, err, signin.ErrNotAllowed)
	})
}

// inactiveUser is an invited account not activated yet, found by its id.
func inactiveUser(t *testing.T, m *mocks) users.User {
	t.Helper()
	usr := usersMocks.NewUser(t)
	id := types.NewIDV7Random()
	usr.On("ID").Return(id).Maybe()
	usr.On("Active").Return(false).Maybe()
	usr.On("Email").Return("foo@bar.com").Maybe()
	m.users.On("Get", mock.Anything, id).Return(usr, nil).Maybe()
	m.users.On("Get", mock.Anything, id, mock.Anything).Return(usr, nil).Maybe()
	return usr
}

// appleKey is a Sign in with Apple key and its PEM (PKCS #8, as Apple
// gives it).
func appleKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}
