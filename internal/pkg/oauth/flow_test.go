package oauth_test

import (
	"crypto/sha256"
	"net/url"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const (
	testClientID = "client-1"
	redirectURI  = "https://app.example/callback"
	issuer       = "https://api.example/oauth/acme"
)

// flow is an authorization in progress: a public client of a workspace,
// and its user.
type flow struct {
	i      *oauth.Instance
	m      *mocks
	ws     types.IDV7
	user   types.IDV7
	client types.IDV7
	// request and code are what the flow put in the cache.
	request *entry
	code    *entry
}

func newFlow(t *testing.T) *flow {
	t.Helper()
	i, m := getInstance(t)
	return &flow{i: i, m: m, ws: types.NewIDV7Random(), user: types.NewIDV7Random(), client: types.NewIDV7Random()}
}

// expectClient answers the client, by its client_id.
func (f *flow) expectClient() {
	f.m.read.ExpectQuery("-- name: SelectOAuthClientByClientID").WithArgs(testClientID).
		WillReturnRows(f.clientRows())
}

// expectClientByID answers the client, by its row id.
func (f *flow) expectClientByID() {
	f.m.read.ExpectQuery("-- name: SelectOAuthClient :one").WithArgs(f.client).WillReturnRows(f.clientRows())
}

func (f *flow) clientRows() *pgxmock.Rows {
	return pgxmock.NewRows(clientColumns).AddRow(
		f.client, testClientID, false, oauth.AuthNone, nil, "Notes app", nil, nil,
		[]string{redirectURI}, nil, time.Now(),
	)
}

func (f *flow) authorizeParams() oauth.AuthorizeParams {
	return oauth.AuthorizeParams{
		Workspace: f.ws, ResponseType: "code", ClientID: testClientID, RedirectURI: redirectURI,
		Scope: "notes:write", State: "xyz", CodeChallenge: challenge, CodeChallengeMethod: "S256",
		Resource: notes, Issuer: issuer,
	}
}

// authorize starts an authorization.
func (f *flow) authorize(t *testing.T) oauth.Request {
	t.Helper()
	f.expectClient()
	f.request = f.m.expectSet(t, "oauth:request:", oauth.RequestLifetime)
	r, c, err := f.i.Authorize(t.Context(), f.authorizeParams())
	require.NoError(t, err)
	assert.Equal(t, f.client, c.ID)
	return r
}

// approve answers an authorization request, and returns the code.
func (f *flow) approve(t *testing.T, r oauth.Request, scopes ...oauth.Scope) string {
	t.Helper()
	f.expectRequest(t)
	f.m.expectAvailable(f.ws, true)
	f.m.expectIncr(f.request, ":answered", oauth.RequestLifetime, 1)
	f.m.expectDelete(f.request)
	f.code = f.m.expectSet(t, "oauth:code:", codeLifetime)
	redirect, err := f.i.Answer(t.Context(), oauth.AnswerParams{
		ID: r.ID, Workspace: f.ws, User: f.user, Approve: true, Scopes: scopes,
	})
	require.NoError(t, err)
	u, err := url.Parse(redirect)
	require.NoError(t, err)
	assert.Equal(t, "xyz", u.Query().Get("state"))
	assert.Equal(t, issuer, u.Query().Get("iss"))
	require.NotEmpty(t, u.Query().Get("code"))
	return u.Query().Get("code")
}

// expectRequest answers the authorization request, with its client.
func (f *flow) expectRequest(t *testing.T) {
	t.Helper()
	f.m.expectGet(t, f.request)
	f.expectClientByID()
}

// expectCode answers the authorization code, once.
func (f *flow) expectCode(t *testing.T) {
	t.Helper()
	f.m.expectGet(t, f.code)
	f.m.expectIncr(f.code, ":used", codeLifetime, 1)
	f.m.expectDelete(f.code)
}

// expectIssue expects a grant, and its tokens.
func (f *flow) expectIssue(t *testing.T, grant types.IDV7, scopes []string) {
	t.Helper()
	f.m.expectAvailable(f.ws, true)
	f.m.expectMember(t, f.ws, f.user)
	f.m.write.ExpectBegin()
	f.m.write.ExpectQuery("-- name: UpsertOAuthGrant").
		WithArgs(f.client, f.user, f.ws, notes, scopes).
		WillReturnRows(pgxmock.NewRows(grantColumns).AddRow(
			grant, f.client, f.user, f.ws, notes, scopes, time.Now(), time.Now(), nil,
		))
	f.m.expectLifetimes()
	f.m.write.ExpectExec("-- name: InsertOAuthToken").
		WithArgs(tokenArgs()...).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	f.m.write.ExpectExec("-- name: InsertOAuthToken").
		WithArgs(tokenArgs()...).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	f.m.write.ExpectCommit()
}

func (f *flow) exchangeParams(code string) oauth.ExchangeParams {
	return oauth.ExchangeParams{
		Workspace: f.ws, Code: code, RedirectURI: redirectURI, ClientID: testClientID, CodeVerifier: verifier,
	}
}

// tokenRows answers a token of a grant.
func (f *flow) tokenRows(token, kind string, grant types.IDV7, resource string, used bool) *pgxmock.Rows {
	hash := sha256.Sum256([]byte(token))
	var usedAt any
	if used {
		usedAt = time.Now()
	}
	scopes := []string{string(notesRead), string(notesWrite)}
	return pgxmock.NewRows(append(tokenColumns, grantColumns...)).AddRow(
		types.NewIDV7Random(), grant, kind, hash[:], scopes, time.Now().Add(time.Hour), usedAt, time.Now(),
		grant, f.client, f.user, f.ws, resource, scopes, time.Now(), time.Now(), nil,
	)
}

// tokenArgs matches the arguments of InsertOAuthToken.
func tokenArgs() []any {
	out := make([]any, 5)
	for k := range out {
		out[k] = pgxmock.AnyArg()
	}
	return out
}

func Test_Instance_Authorize(t *testing.T) {
	t.Run("keeps the request for the consent page", func(t *testing.T) {
		f := newFlow(t)
		r := f.authorize(t)
		assert.Equal(t, notes, r.Resource)
		assert.Equal(t, []oauth.Scope{notesRead, notesWrite}, r.Scopes)
		f.expectRequest(t)
		f.m.read.ExpectQuery("-- name: SelectOAuthClientLogoState").WithArgs(f.client).
			WillReturnRows(pgxmock.NewRows([]string{"source", "image_hash", "fetched_at"}))
		got, c, err := f.i.Request(t.Context(), r.ID)
		require.NoError(t, err)
		assert.Equal(t, r, got)
		assert.Equal(t, "Notes app", c.Name)
		assert.Empty(t, c.LogoHash)
	})

	for name, tc := range map[string]struct {
		change func(*oauth.AuthorizeParams)
		err    error
	}{
		"an unregistered redirect URI":    {func(p *oauth.AuthorizeParams) { p.RedirectURI = "https://evil.example" }, oauth.ErrInvalidRedirectURI},
		"a response type other than code": {func(p *oauth.AuthorizeParams) { p.ResponseType = "token" }, oauth.ErrUnsupportedResponseType},
		"no PKCE":                         {func(p *oauth.AuthorizeParams) { p.CodeChallenge = "" }, oauth.ErrInvalidRequest},
		"plain PKCE":                      {func(p *oauth.AuthorizeParams) { p.CodeChallengeMethod = "plain" }, oauth.ErrInvalidRequest},
		"an unknown resource":             {func(p *oauth.AuthorizeParams) { p.Resource = "" }, oauth.ErrInvalidTarget},
		"only unknown scopes":             {func(p *oauth.AuthorizeParams) { p.Scope = "openid" }, oauth.ErrInvalidScope},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			f := newFlow(t)
			f.expectClient()
			p := f.authorizeParams()
			tc.change(&p)
			_, _, err := f.i.Authorize(t.Context(), p)
			assert.ErrorIs(t, err, tc.err)
		})
	}

	t.Run("refuses an unknown client", func(t *testing.T) {
		f := newFlow(t)
		f.m.read.ExpectQuery("-- name: SelectOAuthClientByClientID").WithArgs(testClientID).
			WillReturnRows(pgxmock.NewRows(clientColumns))
		_, _, err := f.i.Authorize(t.Context(), f.authorizeParams())
		assert.ErrorIs(t, err, oauth.ErrInvalidClient)
	})
}

func Test_Instance_Answer(t *testing.T) {
	t.Run("a denial sends access_denied back", func(t *testing.T) {
		f := newFlow(t)
		r := f.authorize(t)
		f.expectRequest(t)
		f.m.expectIncr(f.request, ":answered", oauth.RequestLifetime, 1)
		f.m.expectDelete(f.request)
		redirect, err := f.i.Answer(t.Context(), oauth.AnswerParams{ID: r.ID, Workspace: f.ws, User: f.user})
		require.NoError(t, err)
		u, err := url.Parse(redirect)
		require.NoError(t, err)
		assert.Equal(t, "access_denied", u.Query().Get("error"))
		assert.Empty(t, u.Query().Get("code"))
	})

	t.Run("refuses a request of another workspace", func(t *testing.T) {
		f := newFlow(t)
		r := f.authorize(t)
		f.expectRequest(t)
		_, err := f.i.Answer(t.Context(), oauth.AnswerParams{
			ID: r.ID, Workspace: types.NewIDV7Random(), User: f.user, Approve: true,
		})
		assert.ErrorIs(t, err, oauth.ErrOtherWorkspace)
	})

	t.Run("refuses an approval without the base scope", func(t *testing.T) {
		f := newFlow(t)
		r := f.authorize(t)
		f.expectRequest(t)
		_, err := f.i.Answer(t.Context(), oauth.AnswerParams{
			ID: r.ID, Workspace: f.ws, User: f.user, Approve: true, Scopes: []oauth.Scope{notesWrite},
		})
		assert.ErrorIs(t, err, oauth.ErrInvalidScope)
	})

	t.Run("refuses an approval while the resource is off", func(t *testing.T) {
		f := newFlow(t)
		r := f.authorize(t)
		f.expectRequest(t)
		f.m.expectAvailable(f.ws, false)
		_, err := f.i.Answer(t.Context(), oauth.AnswerParams{ID: r.ID, Workspace: f.ws, User: f.user, Approve: true})
		assert.ErrorIs(t, err, oauth.ErrUnavailable)
	})

	t.Run("answers once", func(t *testing.T) {
		f := newFlow(t)
		r := f.authorize(t)
		f.approve(t, r)
		f.m.expectMissing("oauth:request:")
		_, err := f.i.Answer(t.Context(), oauth.AnswerParams{ID: r.ID, Workspace: f.ws, User: f.user, Approve: true})
		assert.ErrorIs(t, err, oauth.ErrNoSuchRequest)
	})
}

func Test_Instance_Exchange(t *testing.T) {
	t.Run("grants the approved scopes, once", func(t *testing.T) {
		f := newFlow(t)
		code := f.approve(t, f.authorize(t), notesRead)
		f.expectClient()
		f.expectCode(t)
		f.expectIssue(t, types.NewIDV7Random(), []string{string(notesRead)})
		tokens, err := f.i.Exchange(t.Context(), f.exchangeParams(code))
		require.NoError(t, err)
		assert.NotEmpty(t, tokens.AccessToken)
		assert.NotEmpty(t, tokens.RefreshToken)
		assert.NotEqual(t, tokens.AccessToken, tokens.RefreshToken)
		assert.Equal(t, time.Hour, tokens.ExpiresIn)
		assert.Equal(t, []oauth.Scope{notesRead}, tokens.Scopes)

		f.expectClient()
		f.m.expectMissing("oauth:code:")
		_, err = f.i.Exchange(t.Context(), f.exchangeParams(code))
		assert.ErrorIs(t, err, oauth.ErrInvalidGrant)
	})

	for name, change := range map[string]func(*oauth.ExchangeParams){
		"a wrong verifier":     func(p *oauth.ExchangeParams) { p.CodeVerifier = verifier[1:] + "A" },
		"another redirect URI": func(p *oauth.ExchangeParams) { p.RedirectURI = redirectURI + "/other" },
		"another workspace":    func(p *oauth.ExchangeParams) { p.Workspace = types.NewIDV7Random() },
		"another resource":     func(p *oauth.ExchangeParams) { p.Resource = "boards" },
		"an unknown code":      func(p *oauth.ExchangeParams) { p.Code = "nope" },
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			f := newFlow(t)
			code := f.approve(t, f.authorize(t))
			f.expectClient()
			p := f.exchangeParams(code)
			change(&p)
			if p.Code == code {
				f.expectCode(t)
			} else {
				f.m.expectMissing("oauth:code:")
			}
			_, err := f.i.Exchange(t.Context(), p)
			assert.ErrorIs(t, err, oauth.ErrInvalidGrant)
		})
	}

	t.Run("refuses a user no longer a member", func(t *testing.T) {
		f := newFlow(t)
		code := f.approve(t, f.authorize(t))
		f.expectClient()
		f.expectCode(t)
		f.m.expectAvailable(f.ws, true)
		f.m.users.On("Get", mock.Anything, f.user).Return(testhelpers.GetTestUser(t, f.user), nil).Once()
		f.m.workspaces.On("IsMember", mock.Anything, f.ws, f.user).Return(false, nil).Once()
		_, err := f.i.Exchange(t.Context(), f.exchangeParams(code))
		assert.ErrorIs(t, err, oauth.ErrNotMember)
	})

	t.Run("refuses a locked workspace", func(t *testing.T) {
		f := newFlow(t)
		code := f.approve(t, f.authorize(t))
		f.expectClient()
		f.expectCode(t)
		f.m.expectAvailable(f.ws, true)
		f.m.expectMember(t, f.ws, f.user, repository.WorkspaceStateLocked)
		_, err := f.i.Exchange(t.Context(), f.exchangeParams(code))
		assert.ErrorIs(t, err, oauth.ErrUnavailable)
	})
}

func Test_Instance_Authenticate(t *testing.T) {
	t.Run("an access token of the resource", func(t *testing.T) {
		f := newFlow(t)
		grant := types.NewIDV7Random()
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(f.tokenRows("tok", "access", grant, notes, false))
		f.m.write.ExpectExec("-- name: TouchOAuthGrant").
			WithArgs(grant).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		a, err := f.i.Authenticate(t.Context(), notes, "tok")
		require.NoError(t, err)
		assert.Equal(t, grant, a.Grant.ID)
		assert.Equal(t, notes, a.Grant.Resource)
		assert.True(t, oauth.Has(a.Scopes, notesWrite))
	})

	t.Run("refuses a token of another resource", func(t *testing.T) {
		f := newFlow(t)
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(f.tokenRows("tok", "access", types.NewIDV7Random(), "boards", false))
		_, err := f.i.Authenticate(t.Context(), notes, "tok")
		assert.ErrorIs(t, err, oauth.ErrInvalidToken)
	})

	t.Run("refuses a refresh token", func(t *testing.T) {
		f := newFlow(t)
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(f.tokenRows("tok", "refresh", types.NewIDV7Random(), notes, false))
		_, err := f.i.Authenticate(t.Context(), notes, "tok")
		assert.ErrorIs(t, err, oauth.ErrInvalidToken)
	})

	t.Run("refuses an unknown token", func(t *testing.T) {
		f := newFlow(t)
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(append(tokenColumns, grantColumns...)))
		_, err := f.i.Authenticate(t.Context(), notes, "tok")
		assert.ErrorIs(t, err, oauth.ErrInvalidToken)
	})
}

func Test_Instance_Refresh(t *testing.T) {
	params := func(f *flow) oauth.RefreshParams {
		return oauth.RefreshParams{Workspace: f.ws, RefreshToken: "rt", ClientID: testClientID}
	}

	t.Run("rotates the refresh token, with narrower scopes", func(t *testing.T) {
		f := newFlow(t)
		grant := types.NewIDV7Random()
		f.expectClient()
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(f.tokenRows("rt", "refresh", grant, notes, false))
		f.m.expectAvailable(f.ws, true)
		f.m.expectMember(t, f.ws, f.user)
		f.m.write.ExpectBegin()
		f.m.write.ExpectExec("-- name: UseOAuthRefreshToken").
			WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		f.m.expectLifetimes()
		f.m.write.ExpectExec("-- name: InsertOAuthToken").
			WithArgs(tokenArgs()...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		f.m.write.ExpectExec("-- name: InsertOAuthToken").
			WithArgs(tokenArgs()...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		f.m.write.ExpectCommit()
		p := params(f)
		p.Scope = "notes:read"
		tokens, err := f.i.Refresh(t.Context(), p)
		require.NoError(t, err)
		assert.Equal(t, []oauth.Scope{notesRead}, tokens.Scopes)
	})

	t.Run("a reused refresh token revokes the grant", func(t *testing.T) {
		f := newFlow(t)
		grant := types.NewIDV7Random()
		f.expectClient()
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(f.tokenRows("rt", "refresh", grant, notes, true))
		f.m.write.ExpectExec("-- name: DeleteOAuthGrant").
			WithArgs(grant).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		_, err := f.i.Refresh(t.Context(), params(f))
		assert.ErrorIs(t, err, oauth.ErrInvalidGrant)
	})

	t.Run("refuses another resource", func(t *testing.T) {
		f := newFlow(t)
		f.expectClient()
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(f.tokenRows("rt", "refresh", types.NewIDV7Random(), notes, false))
		p := params(f)
		p.Resource = "boards"
		_, err := f.i.Refresh(t.Context(), p)
		assert.ErrorIs(t, err, oauth.ErrInvalidGrant)
	})

	t.Run("refuses scopes not granted", func(t *testing.T) {
		f := newFlow(t)
		f.expectClient()
		rows := pgxmock.NewRows(append(tokenColumns, grantColumns...)).AddRow(
			types.NewIDV7Random(), types.NewIDV7Random(), "refresh", []byte("h"), []string{string(notesRead)},
			time.Now().Add(time.Hour), nil, time.Now(),
			types.NewIDV7Random(),
			f.client, f.user, f.ws, notes, []string{string(notesRead)}, time.Now(), time.Now(), nil,
		)
		f.m.read.ExpectQuery("-- name: SelectOAuthToken").WithArgs(pgxmock.AnyArg()).WillReturnRows(rows)
		p := params(f)
		p.Scope = "notes:write"
		_, err := f.i.Refresh(t.Context(), p)
		assert.ErrorIs(t, err, oauth.ErrInvalidScope)
	})
}
