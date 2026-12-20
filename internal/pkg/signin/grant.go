package signin

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// SignedIn is a sign-in at a provider, traded for its session.
type SignedIn struct {
	User      users.User
	Workspace types.IDV7
	// Provider is the session's method.
	Provider string
	// MFA tells that the provider already checked a second factor (Apple,
	// Microsoft with mfa in amr).
	MFA bool
	// AuthenticatedAt is when the user last proved who they are, for an
	// app's sign-in ([Instance.TradeApp]): the browser's. Zero for a
	// sign-in that happens now.
	AuthenticatedAt time.Time
}

// grant is what a one-time code stands for, kept in the cache.
type grant struct {
	Intent string     `json:"intent"`
	User   types.IDV7 `json:"user"`
	// Workspace is zero, and left out, for an app's code given outside any
	// workspace (IntentApp, an instance admin's).
	Workspace  types.IDV7 `json:"workspace,omitzero"`
	Provider   string     `json:"provider"`
	Subject    string     `json:"subject"`
	Email      string     `json:"email"`
	Link       bool       `json:"link,omitempty"`
	MFA        bool       `json:"mfa,omitempty"`
	Activation string     `json:"activation,omitempty"`
	// RefreshToken is a connection's, encrypted.
	RefreshToken string `json:"refresh_token,omitempty"`
	// Challenge is the app's PKCE challenge (IntentApp, IntentAppReauth).
	Challenge string `json:"challenge,omitempty"`
	// AuthenticatedAt is when the browser's session that asked for an
	// app's code last proved who the user is (IntentApp, IntentAppReauth).
	AuthenticatedAt time.Time `json:"authenticated_at,omitzero"`
}

// TradeSignIn trades the one-time code of a sign-in in a workspace (the
// session's, not valid outside one): the identity is linked on its first
// sign-in, which the user is told by mail, and an invited account is
// activated. A code works once, for
// [CodeTTL] ([ErrInvalidCode] otherwise).
func (i *Instance) TradeSignIn(ctx context.Context, code string, workspace types.NullIDV7) (SignedIn, error) {
	g, err := i.takeGrant(ctx, code)
	if err != nil {
		return SignedIn{}, err
	}
	if g.Intent != IntentSignIn && g.Intent != IntentActivate || !workspace.Valid || workspace.IDV7 != g.Workspace {
		return SignedIn{}, ErrInvalidCode
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return SignedIn{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	if g.Link {
		if _, err = q.InsertAuthIdentity(ctx, &repository.InsertAuthIdentityParams{
			UserID: g.User, Provider: g.Provider, Subject: g.Subject, Email: g.Email,
			Connection: connectionID(g.Provider), RefreshToken: db.NullString(g.RefreshToken),
		}); err != nil {
			if db.IsUniqueViolation(err) {
				return SignedIn{}, ErrInvalidCode
			}
			return SignedIn{}, db.Error(err)
		}
	} else if err = i.useIdentity(ctx, q, g); err != nil {
		return SignedIn{}, err
	}
	usr, err := i.users.Get(ctx, g.User, tx...)
	if err != nil {
		return SignedIn{}, fmt.Errorf("failed to read the account: %w", err)
	}
	if g.Intent == IntentActivate {
		if usr, err = i.activate(ctx, g, tx[0]); err != nil {
			return SignedIn{}, err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return SignedIn{}, err
	}
	if g.Intent == IntentActivate {
		// Activated in this transaction: a read before the commit may
		// have cached the account as still inactive.
		usr.ForgetCache(ctx)
	}
	if g.Link {
		i.notifyLinked(ctx, usr, workspace, g.Provider)
	}
	return SignedIn{User: usr, Workspace: g.Workspace, Provider: g.Provider, MFA: g.MFA}, nil
}

// TradeReauth trades the one-time code of a re-authentication of user
// ([ErrInvalidCode] for another user's, or another sign-in's). It returns
// whether the provider checked a second factor.
func (i *Instance) TradeReauth(ctx context.Context, code string, user types.IDV7) (bool, error) {
	g, err := i.takeGrant(ctx, code)
	if err != nil {
		return false, err
	}
	if g.Intent != IntentReauth || g.User != user {
		return false, ErrInvalidCode
	}
	if err = i.useIdentity(ctx, i.db.Write().GetRepository(), g); err != nil {
		return false, err
	}
	return g.MFA, nil
}

// keepGrant keeps what a one-time code stands for, for [CodeTTL], and
// returns the code.
func (i *Instance) keepGrant(ctx context.Context, g grant) (string, error) {
	code, err := randomToken()
	if err != nil {
		return "", err
	}
	if err = i.keepGrantAs(ctx, code, g, CodeTTL); err != nil {
		return "", err
	}
	return code, nil
}

// keepGrantAs keeps what a given one-time code stands for, for ttl.
func (i *Instance) keepGrantAs(ctx context.Context, code string, g grant, ttl time.Duration) error {
	if err := i.store.Set(ctx, grantKey(code), g, ttl); err != nil {
		return fmt.Errorf("failed to keep the sign-in: %w", err)
	}
	return nil
}

// takeGrant reads what a one-time code stands for, once.
func (i *Instance) takeGrant(ctx context.Context, code string) (grant, error) {
	var g grant
	key := grantKey(code)
	if code == "" || i.store.Get(ctx, key, &g) != nil {
		return grant{}, ErrInvalidCode
	}
	if i.store.Incr(ctx, usedKey(key), OOBCodeTTL) != 1 {
		return grant{}, ErrInvalidCode
	}
	i.store.Delete(ctx, key)
	return g, nil
}

// useIdentity records a sign-in with a linked identity.
func (i *Instance) useIdentity(ctx context.Context, q repository.Querier, g grant) error {
	row, err := q.SelectAuthIdentityBySubject(ctx, &repository.SelectAuthIdentityBySubjectParams{
		Provider: g.Provider, Subject: g.Subject,
	})
	if db.IsErrNotFound(err) || err == nil && row.User != g.User {
		return ErrInvalidCode
	}
	if err != nil {
		return db.Error(err)
	}
	email := g.Email
	if email == "" {
		email = row.Email
	}
	if _, err = q.UseAuthIdentity(ctx, &repository.UseAuthIdentityParams{
		Email: email, RefreshToken: db.NullString(g.RefreshToken), ID: row.ID,
	}); err != nil {
		return db.Error(err)
	}
	return nil
}

// activate activates the invited account of a sign-in, using its
// invitation, and tells them by mail.
func (i *Instance) activate(ctx context.Context, g grant, tx pgx.Tx) (users.User, error) {
	invited, err := i.auth.ParseOneTimeToken(ctx, g.Activation, mails.ActivateOTTUsage, true, tx)
	if err != nil || invited.ID() != g.User {
		return nil, ErrInvalidCode
	}
	active := true
	usr, err := i.users.Update(ctx, i.auth, g.User, users.UpdateParams{Active: &active}, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to activate the account: %w", err)
	}
	if !i.mailing.Enabled(ctx) {
		return usr, nil
	}
	ws := types.NewNullIDV7FromIDV7(&g.Workspace)
	msg, err := mails.AccountActivated(ctx, usr, ws)
	if err != nil {
		return nil, fmt.Errorf("failed to generate mail: %w", err)
	}
	if _, err = i.mailing.NewMail(ctx, msg, tx); err != nil {
		i.logger.Warn("failed to send the activation mail", zap.Error(err))
	}
	return usr, nil
}

// findIdentity finds the user an identity is linked to.
func (i *Instance) findIdentity(ctx context.Context, id Identity) (types.IDV7, bool, error) {
	row, err := i.db.Read().GetRepository().SelectAuthIdentityBySubject(ctx,
		&repository.SelectAuthIdentityBySubjectParams{Provider: id.Provider, Subject: id.Subject})
	if db.IsErrNotFound(err) {
		return types.IDV7{}, false, nil
	}
	if err != nil {
		return types.IDV7{}, false, db.Error(err)
	}
	return row.User, true, nil
}

func grantKey(code string) string {
	return "signin_code:" + hashToken(code)
}
