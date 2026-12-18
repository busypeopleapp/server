package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Token kinds, as stored.
const (
	kindAccess  = "access"
	kindRefresh = "refresh"
	tokenBytes  = 32
)

// ExchangeParams is a token request with an authorization code.
type ExchangeParams struct {
	Workspace    types.IDV7
	Code         string
	RedirectURI  string
	ClientID     string
	ClientSecret string
	CodeVerifier string
	// Resource, when sent, is the name of the resource the caller found
	// from the `resource` parameter's URL: that of the authorization.
	Resource string
}

// RefreshParams is a token request with a refresh token.
type RefreshParams struct {
	Workspace    types.IDV7
	RefreshToken string
	ClientID     string
	ClientSecret string
	// Scope narrows the new access token; empty, the grant's scopes.
	Scope string
	// Resource, when sent, is the name of the grant's resource.
	Resource string
}

// Tokens is what a token request gives.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
	Scopes       []Scope
}

// Access is what an access token lets its bearer do.
type Access struct {
	Grant  Grant
	Scopes []Scope
}

// Exchange trades an authorization code for tokens, once: the client and
// its redirect URI are those of the authorization, the PKCE verifier
// matches its challenge, the resource is still available and the user still an
// active member. It grants the client (or replaces the scopes of the grant
// it has).
func (i *Instance) Exchange(ctx context.Context, p ExchangeParams) (Tokens, error) {
	c, err := i.AuthenticateClient(ctx, p.ClientID, p.ClientSecret)
	if err != nil {
		return Tokens{}, err
	}
	var cd code
	if p.Code == "" || i.cache.Get(ctx, codeKey(p.Code), &cd) != nil {
		return Tokens{}, fmt.Errorf("%w: unknown or expired code", ErrInvalidGrant)
	}
	if i.cache.Incr(ctx, codeKey(p.Code)+":used", codeLifetime) != 1 {
		return Tokens{}, fmt.Errorf("%w: code already used", ErrInvalidGrant)
	}
	i.cache.Delete(ctx, codeKey(p.Code))
	switch {
	case cd.Client != c.ID || cd.Workspace != p.Workspace:
		return Tokens{}, fmt.Errorf("%w: code of another client or workspace", ErrInvalidGrant)
	case p.RedirectURI != cd.RedirectURI:
		return Tokens{}, fmt.Errorf("%w: redirect_uri differs from the authorization's", ErrInvalidGrant)
	case !verifyPKCE(p.CodeVerifier, cd.CodeChallenge):
		return Tokens{}, fmt.Errorf("%w: code_verifier does not match", ErrInvalidGrant)
	case p.Resource != "" && p.Resource != cd.Resource:
		return Tokens{}, fmt.Errorf("%w: resource differs from the authorization's", ErrInvalidGrant)
	}
	if err = i.requireAllowed(ctx, cd.Resource, cd.Workspace, cd.User); err != nil {
		return Tokens{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return Tokens{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	g, err := q.UpsertOAuthGrant(ctx, &repository.UpsertOAuthGrantParams{
		Client: c.ID, UserID: cd.User, Workspace: cd.Workspace, Resource: cd.Resource, Scopes: fromScopes(cd.Scopes),
	})
	if err != nil {
		i.logger.Warn("failed to grant an oauth client", zap.Error(err))
		return Tokens{}, db.Error(err)
	}
	out, err := i.issue(ctx, q, g.ID, cd.Scopes, cd.Scopes)
	if err != nil {
		return Tokens{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Tokens{}, err
	}
	ServerTokensIssuedTotal.Inc("authorization_code")
	return out, nil
}

// Refresh trades a refresh token for new tokens, once: using it again
// revokes the grant (RFC 9700 §4.14), as it may have been stolen. The
// resource must still be available and the user still an active member.
func (i *Instance) Refresh(ctx context.Context, p RefreshParams) (Tokens, error) {
	c, err := i.AuthenticateClient(ctx, p.ClientID, p.ClientSecret)
	if err != nil {
		return Tokens{}, err
	}
	row, err := i.db.Read().GetRepository().SelectOAuthToken(ctx, hashToken(p.RefreshToken))
	if db.IsErrNotFound(err) || (err == nil && row.OauthToken.Kind != kindRefresh) {
		return Tokens{}, fmt.Errorf("%w: unknown refresh token", ErrInvalidGrant)
	}
	if err != nil {
		return Tokens{}, db.Error(err)
	}
	t, g := row.OauthToken, row.OauthGrant
	switch {
	case g.Client != c.ID || g.Workspace != p.Workspace:
		return Tokens{}, fmt.Errorf("%w: refresh token of another client or workspace", ErrInvalidGrant)
	case p.Resource != "" && p.Resource != g.Resource:
		return Tokens{}, fmt.Errorf("%w: refresh token of another resource", ErrInvalidGrant)
	case t.UsedAt.Valid:
		i.revokeReused(ctx, g.ID)
		return Tokens{}, fmt.Errorf("%w: refresh token already used, the grant is revoked", ErrInvalidGrant)
	case time.Now().After(t.ExpiresAt):
		return Tokens{}, fmt.Errorf("%w: expired refresh token", ErrInvalidGrant)
	}
	scopes := toScopes(t.Scopes)
	access, err := narrowScopes(g.Resource, scopes, p.Scope)
	if err != nil {
		return Tokens{}, err
	}
	if err = i.requireAllowed(ctx, g.Resource, g.Workspace, g.User); err != nil {
		return Tokens{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return Tokens{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	n, err := q.UseOAuthRefreshToken(ctx, t.ID)
	if err != nil {
		return Tokens{}, db.Error(err)
	}
	if n == 0 {
		// Used meanwhile, by another request with the same token.
		db.RollbackIfNeeded(ctx, &ownTx, i.logger)
		i.revokeReused(ctx, g.ID)
		return Tokens{}, fmt.Errorf("%w: refresh token already used, the grant is revoked", ErrInvalidGrant)
	}
	out, err := i.issue(ctx, q, g.ID, access, scopes)
	if err != nil {
		return Tokens{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Tokens{}, err
	}
	ServerTokensIssuedTotal.Inc("refresh_token")
	return out, nil
}

// Authenticate returns what an access token for a resource lets its
// bearer do, and records the use of its grant. A token for another
// resource is [ErrInvalidToken]. It does not check the resource is
// available nor the user still a member: the resource does, at each call
// ([Instance.RequireAvailable]).
func (i *Instance) Authenticate(ctx context.Context, resource, token string) (Access, error) {
	if token == "" {
		return Access{}, ErrInvalidToken
	}
	row, err := i.db.Read().GetRepository().SelectOAuthToken(ctx, hashToken(token))
	if db.IsErrNotFound(err) {
		return Access{}, ErrInvalidToken
	}
	if err != nil {
		return Access{}, db.Error(err)
	}
	if row.OauthToken.Kind != kindAccess || row.OauthGrant.Resource != resource ||
		time.Now().After(row.OauthToken.ExpiresAt) {
		return Access{}, ErrInvalidToken
	}
	if err = i.db.Write().GetRepository().TouchOAuthGrant(ctx, row.OauthGrant.ID); err != nil {
		i.logger.Warn("failed to record the use of an oauth grant", zap.Error(err))
	}
	return Access{Grant: grantFromDB(&row.OauthGrant), Scopes: toScopes(row.OauthToken.Scopes)}, nil
}

// requireAllowed checks a resource is available in the workspace, the
// user an active member of it, and the workspace not locked.
func (i *Instance) requireAllowed(ctx context.Context, resource string, workspace, user types.IDV7) error {
	if err := i.RequireAvailable(ctx, resource, workspace); err != nil {
		return err
	}
	u, err := i.users.Get(ctx, user)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotMember, err)
	}
	if !u.Active() {
		return ErrNotMember
	}
	member, err := i.workspaces.IsMember(ctx, workspace, user)
	if err != nil {
		return fmt.Errorf("failed to check workspace membership: %w", err)
	}
	if !member {
		return ErrNotMember
	}
	ws, err := i.workspaces.Get(ctx, workspace)
	if err != nil {
		return fmt.Errorf("failed to read the workspace: %w", err)
	}
	if ws.State() == repository.WorkspaceStateLocked {
		return fmt.Errorf("%w (the workspace is locked)", ErrUnavailable)
	}
	return nil
}

// issue makes an access token (with `access` scopes) and a refresh token
// (with `refresh` scopes) of a grant.
func (i *Instance) issue(
	ctx context.Context,
	q repository.TXQuerier,
	grant types.IDV7,
	access, refresh []Scope,
) (Tokens, error) {
	accessLifetime, err := i.settings.GetDuration(ctx, SettingsCategory, SettingsAccessTokenLifetime)
	if err != nil {
		return Tokens{}, fmt.Errorf("failed to read the access token lifetime: %w", err)
	}
	refreshLifetime, err := i.settings.GetDuration(ctx, SettingsCategory, SettingsRefreshTokenLifetime)
	if err != nil {
		return Tokens{}, fmt.Errorf("failed to read the refresh token lifetime: %w", err)
	}
	out := Tokens{ExpiresIn: accessLifetime, Scopes: access}
	now := time.Now()
	for _, t := range []struct {
		kind   string
		dest   *string
		scopes []Scope
		ttl    time.Duration
	}{
		{kindAccess, &out.AccessToken, access, accessLifetime},
		{kindRefresh, &out.RefreshToken, refresh, refreshLifetime},
	} {
		if *t.dest, err = randomToken(tokenBytes); err != nil {
			return Tokens{}, err
		}
		if err = q.InsertOAuthToken(ctx, &repository.InsertOAuthTokenParams{
			GrantID: grant, Kind: t.kind, TokenHash: hashToken(*t.dest), Scopes: fromScopes(t.scopes),
			ExpiresAt: now.Add(t.ttl),
		}); err != nil {
			i.logger.Warn("failed to store an oauth token", zap.Error(err))
			return Tokens{}, db.Error(err)
		}
	}
	return out, nil
}

// revokeReused revokes a grant whose refresh token was used twice.
func (i *Instance) revokeReused(ctx context.Context, grant types.IDV7) {
	ServerRefreshReusesTotal.Inc()
	if _, err := i.db.Write().GetRepository().DeleteOAuthGrant(ctx, grant); err != nil {
		i.logger.Error("failed to revoke a grant whose refresh token was reused", zap.Error(err))
		return
	}
	i.logger.Warn("revoked a grant whose refresh token was reused", zap.String("grant", grant.String()))
}

// narrowScopes reads the scopes a refresh asks for the new access token:
// among those granted; empty, all of them.
func narrowScopes(resource string, granted []Scope, scope string) ([]Scope, error) {
	if scope == "" {
		return granted, nil
	}
	spec, err := Resource(resource)
	if err != nil {
		return nil, err
	}
	access, err := spec.ParseScopes(scope)
	if err != nil {
		return nil, err
	}
	for _, s := range access {
		if !slices.Contains(granted, s) {
			return nil, fmt.Errorf("%w: %s was not granted", ErrInvalidScope, s)
		}
	}
	return access, nil
}

// verifyPKCE checks a code verifier against its S256 challenge.
func verifyPKCE(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}
