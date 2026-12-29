package integrations

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// SetupCodeLifetime is how long a setup code may be exchanged.
	SetupCodeLifetime = 5 * time.Minute
	// TokenLifetime is how long an access token lasts.
	TokenLifetime = time.Hour
	// secretBytes is the size of the random secrets and tokens.
	secretBytes = 32
)

// setupCode is what a setup code stands for, in the cache.
type setupCode struct {
	Integration types.IDV7 `json:"integration"`
	Workspace   types.IDV7 `json:"workspace"`
	// Managed is a code the server posts to the integration itself, without
	// an admin's browser ([Instance.Put]).
	Managed bool `json:"managed,omitempty"`
}

// Credentials is what an integration gets from the setup exchange. The
// secrets are given once.
type Credentials struct {
	Integration   types.IDV7
	Workspace     types.IDV7
	WorkspaceSlug string
	Bot           types.IDV7
	// ClientSecret, with the integration's id, gets access tokens.
	ClientSecret string
	// SigningSecret signs the webhooks sent to it.
	SigningSecret string
	// TokenURL is where it gets its access tokens.
	TokenURL string
	Scopes   []Scope
	Events   []Event
}

// Token is an access token issued to an integration.
type Token struct {
	AccessToken string
	ExpiresIn   time.Duration
	Scopes      []Scope
}

// Access is what an access token lets its integration do.
type Access struct {
	Integration types.IDV7
	Workspace   types.IDV7
	Bot         types.IDV7
	Scopes      []Scope
	ExpiresAt   time.Time
	// Generation is the generation of the integration's secret: a
	// realtime socket opened with the token closes when it changes.
	Generation int32
}

// SetupRedirect gives where to send an admin's browser to set an
// integration up: its manifest's setup_url with a single-use code (valid
// [SetupCodeLifetime]), the integration's id, the API's URL and where to
// send them back (the integration's page in the web app). It may be
// asked again, until the integration exchanges a code.
func (i *Instance) SetupRedirect(ctx context.Context, workspace, id types.IDV7) (string, error) {
	in, err := i.Get(ctx, workspace, id)
	if err != nil {
		return "", err
	}
	back, err := i.pageLink(ctx, workspace, id)
	if err != nil {
		return "", err
	}
	code, err := i.newSetupCode(ctx, setupCode{Integration: id, Workspace: workspace})
	if err != nil {
		return "", err
	}
	return i.redirect(in.Manifest.SetupURL, id, code, back)
}

// Exchange trades a setup code for the integration's credentials, once:
// a new client secret (the previous one stops working, with its tokens)
// and signing secret. [ErrInvalidCode] for an unknown, expired or used
// code, or an integration removed meanwhile; [ErrUnavailable] when
// integrations are off in its workspace.
func (i *Instance) Exchange(ctx context.Context, code string) (Credentials, error) {
	var sc setupCode
	if code == "" || i.cache.Get(ctx, setupCodeKey(code), &sc) != nil {
		return Credentials{}, ErrInvalidCode
	}
	// Checked before the code is used up: it works once they are on again.
	if err := i.Availability(ctx, sc.Workspace); err != nil {
		return Credentials{}, err
	}
	if i.cache.Incr(ctx, setupCodeKey(code)+":used", SetupCodeLifetime) != 1 {
		return Credentials{}, ErrInvalidCode
	}
	i.cache.Delete(ctx, setupCodeKey(code))
	ws, wsErr := i.workspaces.Get(ctx, sc.Workspace)
	if wsErr != nil {
		return Credentials{}, fmt.Errorf("failed to read the integration's workspace: %w", wsErr)
	}

	secret := randomToken(secretBytes)
	if sc.Managed {
		secret = i.managedSecret(code)
	}
	var in Integration
	exchangeErr := i.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		in, err = i.activate(ctx, tx, sc, code, secret)
		return err
	})
	if errors.Is(exchangeErr, ErrNoSuchIntegration) {
		return Credentials{}, ErrInvalidCode
	}
	if exchangeErr != nil {
		return Credentials{}, exchangeErr
	}
	return Credentials{
		Integration:   in.ID,
		Workspace:     in.Workspace,
		WorkspaceSlug: ws.Slug(),
		Bot:           in.Bot,
		ClientSecret:  secret,
		SigningSecret: i.SigningSecret(in),
		TokenURL:      string(i.publicURL) + "/oauth/" + ws.Slug() + "/token",
		Scopes:        in.Manifest.Scopes,
		Events:        in.Manifest.Events,
	}, nil
}

// RotateSecret drops an integration's secret and tokens at once: it has
// to run the setup again, through the redirect returned.
func (i *Instance) RotateSecret(ctx context.Context, workspace, id, admin types.IDV7) (string, error) {
	if err := i.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := i.lockForUpdate(ctx, tx, workspace, id); err != nil {
			return err
		}
		return i.dropSecret(ctx, tx, id, &admin, map[string]string{"secret": "rotated"})
	}); err != nil {
		return "", err
	}
	return i.SetupRedirect(ctx, workspace, id)
}

// SigningSecret is the secret that signs the webhooks sent to an
// integration: derived from the instance's key, the integration and the
// generation of its secret, so each new secret brings a new one.
func (i *Instance) SigningSecret(in Integration) string {
	mac := hmac.New(sha256.New, i.sensitiveKey)
	mac.Write([]byte("integration-signing:" + in.ID.String() + ":" + strconv.Itoa(int(in.secretGeneration))))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// IssueToken gives an integration an access token (OAuth client
// credentials), from its id and secret, in the workspace of the token
// endpoint. [ErrInvalidClient] when it is unknown there, not set up,
// removed or the secret is wrong; [ErrUnavailable] when integrations are
// off in the workspace.
func (i *Instance) IssueToken(ctx context.Context, workspace types.IDV7, clientID, secret string) (Token, error) {
	id, err := types.NewIDV7(clientID)
	if err != nil || secret == "" {
		return Token{}, ErrInvalidClient
	}
	row, err := i.db.Read().GetRepository().SelectIntegration(ctx, &repository.SelectIntegrationParams{
		ID: id, Workspace: workspace,
	})
	if db.IsErrNotFound(err) {
		return Token{}, ErrInvalidClient
	}
	if err != nil {
		return Token{}, db.Error(err)
	}
	if row.RemovedAt.Valid || row.State != stateActive ||
		subtle.ConstantTimeCompare(row.SecretHash, hashToken(secret)) != 1 {
		return Token{}, ErrInvalidClient
	}
	if err = i.Availability(ctx, workspace); err != nil {
		return Token{}, err
	}
	in, err := fromRow(row)
	if err != nil {
		return Token{}, err
	}
	token := randomToken(secretBytes)
	if err = i.db.Write().GetRepository().InsertIntegrationToken(ctx, &repository.InsertIntegrationTokenParams{
		Token: hashToken(token), Integration: id, ExpiresAt: time.Now().Add(TokenLifetime),
	}); err != nil {
		return Token{}, db.Error(err)
	}
	return Token{AccessToken: token, ExpiresIn: TokenLifetime, Scopes: in.Manifest.Scopes}, nil
}

// Authenticate reads an access token: [ErrInvalidToken] when it is
// unknown or expired, or its integration was removed or must run its
// setup again; [ErrUnavailable] when integrations are off in its
// workspace.
func (i *Instance) Authenticate(ctx context.Context, token string) (Access, error) {
	if token == "" {
		return Access{}, ErrInvalidToken
	}
	row, err := i.db.Read().GetRepository().SelectIntegrationToken(ctx, hashToken(token))
	if db.IsErrNotFound(err) {
		return Access{}, ErrInvalidToken
	}
	if err != nil {
		return Access{}, db.Error(err)
	}
	in, err := fromRow(&row.Integration)
	if err != nil {
		return Access{}, err
	}
	if err = i.Availability(ctx, in.Workspace); err != nil {
		return Access{}, err
	}
	return Access{
		Integration: in.ID,
		Workspace:   in.Workspace,
		Bot:         in.Bot,
		Scopes:      in.Manifest.Scopes,
		ExpiresAt:   row.TokenExpiresAt,
		Generation:  in.secretGeneration,
	}, nil
}

// activate gives an integration the client secret of the exchange of code, in
// tx: the previous one and its tokens stop working.
func (i *Instance) activate(
	ctx context.Context,
	tx pgx.Tx,
	sc setupCode,
	code, secret string,
) (Integration, error) {
	now, err := i.lockForUpdate(ctx, tx, sc.Workspace, sc.Integration)
	if err != nil {
		return Integration{}, err
	}
	// A setup without a browser replaces none that was done meanwhile, and
	// stops working once the server gave it up.
	if sc.Managed && (now.SetUp || i.cache.Exists(ctx, setupCancelledKey(code))) {
		return Integration{}, ErrInvalidCode
	}
	q := i.db.Write().GetRepository().WithTx(tx)
	if err = q.DeleteIntegrationTokens(ctx, sc.Integration); err != nil {
		return Integration{}, db.Error(err)
	}
	row, err := q.ActivateIntegration(ctx, &repository.ActivateIntegrationParams{
		ID: sc.Integration, SecretHash: hashToken(secret),
	})
	if err != nil {
		return Integration{}, db.Error(err)
	}
	in, err := fromRow(row)
	if err != nil {
		return Integration{}, err
	}
	if err = i.log(ctx, tx, repository.AdminLogActionUpdate, in, nil, map[string]string{"setup": "done"}); err != nil {
		return Integration{}, err
	}
	return in, i.changed(ctx, tx, in, false)
}

// dropSecret drops the secret and tokens of an integration, locked in tx: it
// waits for its setup again. metadata tells the admin log why.
func (i *Instance) dropSecret(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	admin *types.IDV7,
	metadata map[string]string,
) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	if err := q.DeleteIntegrationTokens(ctx, id); err != nil {
		return db.Error(err)
	}
	row, err := q.ResetIntegrationSecret(ctx, id)
	if err != nil {
		return db.Error(err)
	}
	in, err := fromRow(row)
	if err != nil {
		return err
	}
	if err = i.log(ctx, tx, repository.AdminLogActionUpdate, in, admin, metadata); err != nil {
		return err
	}
	return i.changed(ctx, tx, in, false)
}

// newSetupCode makes a setup code, kept until it is exchanged or expires.
func (i *Instance) newSetupCode(ctx context.Context, sc setupCode) (string, error) {
	code := randomToken(secretBytes)
	if err := i.cache.Set(ctx, setupCodeKey(code), sc, SetupCodeLifetime); err != nil {
		return "", fmt.Errorf("failed to keep a setup code: %w", err)
	}
	return code, nil
}

// setupCodeKey is the cache key of a setup code: its hash, so the cache
// never holds a usable code.
func setupCodeKey(code string) string {
	return "integration_setup:" + hex.EncodeToString(hashToken(code))
}

// pageLink is the integration's page in the web app: where its own pages
// send the admin back.
func (i *Instance) pageLink(ctx context.Context, workspace, id types.IDV7) (string, error) {
	back, err := i.workspaces.BuildLink(
		ctx,
		types.NewNullIDV7FromIDV7(&workspace),
		"/workspace/integrations/"+id.String(),
	)
	if err != nil {
		return "", fmt.Errorf("failed to build the integration's page link: %w", err)
	}
	return back, nil
}

// redirect is a page of an integration (its setup or its settings) with
// what it needs in its query: a code, the integration's id, the API's URL
// and where to send the admin back.
func (i *Instance) redirect(page string, id types.IDV7, code, back string) (string, error) {
	u, err := url.Parse(page)
	if err != nil {
		return "", fmt.Errorf("failed to read the URL of an integration's page: %w", err)
	}
	q := u.Query()
	q.Set("code", code)
	q.Set("installation", id.String())
	q.Set("api_url", string(i.publicURL))
	q.Set("return_url", back)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
