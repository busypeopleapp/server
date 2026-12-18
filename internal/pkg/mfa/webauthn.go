package mfa

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// WebAuthnEnrollment is a security key or passkey being added: the
// browser creates a credential from Options, then the user confirms it.
type WebAuthnEnrollment struct {
	// Ceremony identifies the enrollment at its confirmation.
	Ceremony string
	// Options is the `publicKey` object of navigator.credentials.create,
	// in its W3C JSON form (binary values in base64url).
	Options json.RawMessage
	Expires time.Time
}

// Assertion asks the browser for a security key or passkey: Options is
// the `publicKey` object of navigator.credentials.get, in its W3C JSON
// form.
type Assertion struct {
	// Ceremony identifies the assertion when it is answered.
	Ceremony string
	Options  json.RawMessage
	Expires  time.Time
}

// pendingWebAuthn is a WebAuthn ceremony waiting in the cache.
type pendingWebAuthn struct {
	User      types.IDV7           `json:"user"`
	Workspace types.NullIDV7       `json:"workspace"`
	Session   webauthn.SessionData `json:"session"`
}

// webauthnUser is a user as go-webauthn sees it: the user handle is the
// user's id, the name their email (or id, for an assertion, where it is
// not shown).
type webauthnUser struct {
	id          types.IDV7
	name        string
	credentials []webauthn.Credential
}

// WebAuthnID implements webauthn.User.
func (u *webauthnUser) WebAuthnID() []byte { return u.id.ID[:] }

// WebAuthnName implements webauthn.User.
func (u *webauthnUser) WebAuthnName() string { return u.name }

// WebAuthnDisplayName implements webauthn.User.
func (u *webauthnUser) WebAuthnDisplayName() string { return u.name }

// WebAuthnCredentials implements webauthn.User.
func (u *webauthnUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// StartWebAuthn starts adding a security key or passkey for a user, whose
// email names the account on the key, from the address of a workspace (or
// of the instance, without one). It is confirmed by
// [Instance.ConfirmWebAuthn] within ten minutes, from the same address.
func (i *Instance) StartWebAuthn(
	ctx context.Context,
	user types.IDV7,
	email string,
	workspace types.NullIDV7,
) (WebAuthnEnrollment, error) {
	if err := i.checkKind(ctx, KindWebAuthn); err != nil {
		return WebAuthnEnrollment{}, err
	}
	rp, err := i.relyingParty(ctx, workspace)
	if err != nil {
		return WebAuthnEnrollment{}, err
	}
	u, _, err := i.webauthnUser(ctx, user, email)
	if err != nil {
		return WebAuthnEnrollment{}, err
	}
	exclusions := make([]protocol.CredentialDescriptor, 0, len(u.credentials))
	for _, c := range u.credentials {
		exclusions = append(exclusions, c.Descriptor())
	}
	creation, session, err := rp.BeginRegistration(u,
		webauthn.WithExclusions(exclusions),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementDiscouraged),
	)
	if err != nil {
		return WebAuthnEnrollment{}, fmt.Errorf("failed to start the registration: %w", err)
	}
	options, err := json.Marshal(creation.Response)
	if err != nil {
		return WebAuthnEnrollment{}, fmt.Errorf("failed to encode the registration options: %w", err)
	}
	ceremony, err := i.keepWebAuthn(
		ctx,
		enrollmentKey,
		pendingWebAuthn{User: user, Workspace: workspace, Session: *session},
	)
	if err != nil {
		return WebAuthnEnrollment{}, err
	}
	return WebAuthnEnrollment{Ceremony: ceremony, Options: options, Expires: time.Now().Add(enrollmentTTL)}, nil
}

// ConfirmWebAuthn adds the security key or passkey of an enrollment from
// the credential the browser created (PublicKeyCredential in its W3C JSON
// form), and tells the user by mail. An invalid credential is [ErrInvalidCode]. The first factor of a
// user comes with new recovery codes, returned once; nil otherwise.
func (i *Instance) ConfirmWebAuthn(
	ctx context.Context,
	user types.IDV7,
	ceremony, name string,
	credential []byte,
) (Factor, []string, error) {
	var pending pendingWebAuthn
	if err := i.store.Get(ctx, enrollmentKey(ceremony), &pending); err != nil || pending.User != user {
		return Factor{}, nil, ErrNoSuchEnrollment
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return Factor{}, nil, ErrInvalidCode
	}
	rp, err := i.relyingParty(ctx, pending.Workspace)
	if err != nil {
		return Factor{}, nil, err
	}
	u, _, err := i.webauthnUser(ctx, user, "")
	if err != nil {
		return Factor{}, nil, err
	}
	created, err := rp.CreateCredential(u, pending.Session, parsed)
	if err != nil {
		i.logger.Info("refused a security key", zap.String("user", user.String()), zap.Error(err))
		return Factor{}, nil, ErrInvalidCode
	}
	record, err := json.Marshal(created)
	if err != nil {
		return Factor{}, nil, fmt.Errorf("failed to encode the credential: %w", err)
	}
	factor, codes, err := i.addFactor(ctx, user, func(q *repository.Queries) (*repository.UserMfaFactor, error) {
		return q.InsertMFAFactorWebAuthn(ctx, &repository.InsertMFAFactorWebAuthnParams{
			UserID:       user,
			Name:         factorName(name, KindWebAuthn),
			CredentialID: created.ID,
			Credential:   record,
		})
	})
	if db.IsUniqueViolation(err) {
		return Factor{}, nil, ErrInvalidCode
	}
	if err != nil {
		return Factor{}, nil, err
	}
	i.store.Delete(ctx, enrollmentKey(ceremony))
	i.notifyAdded(ctx, user, pending.Workspace, factor)
	return factor, codes, nil
}

// StartAssertion asks a user for one of their security keys or passkeys,
// from the address of a workspace (or of the instance, without one), to
// confirm it is them ([Instance.VerifyAssertion]). A user without one gets
// [ErrNoFactor].
func (i *Instance) StartAssertion(ctx context.Context, user types.IDV7, workspace types.NullIDV7) (Assertion, error) {
	options, session, err := i.beginAssertion(ctx, user, workspace)
	if err != nil {
		return Assertion{}, err
	}
	ceremony, err := i.keepWebAuthn(
		ctx,
		assertionKey,
		pendingWebAuthn{User: user, Workspace: workspace, Session: *session},
	)
	if err != nil {
		return Assertion{}, err
	}
	return Assertion{Ceremony: ceremony, Options: options, Expires: time.Now().Add(ChallengeTTL)}, nil
}

// VerifyAssertion checks the answer of a ceremony of
// [Instance.StartAssertion]: [ErrInvalidCode] when it does not prove the
// user holds one of their keys, [ErrNoSuchEnrollment] for an unknown or
// expired ceremony. The ceremony is over either way.
func (i *Instance) VerifyAssertion(ctx context.Context, user types.IDV7, ceremony string, assertion []byte) error {
	var pending pendingWebAuthn
	if err := i.store.Get(ctx, assertionKey(ceremony), &pending); err != nil || pending.User != user {
		return ErrNoSuchEnrollment
	}
	i.store.Delete(ctx, assertionKey(ceremony))
	return i.verifyAssertion(ctx, user, pending.Workspace, pending.Session, assertion)
}

// beginAssertion starts an assertion of the user's security keys.
func (i *Instance) beginAssertion(
	ctx context.Context,
	user types.IDV7,
	workspace types.NullIDV7,
) (json.RawMessage, *webauthn.SessionData, error) {
	if err := i.checkKind(ctx, KindWebAuthn); err != nil {
		return nil, nil, err
	}
	u, _, err := i.webauthnUser(ctx, user, "")
	if err != nil {
		return nil, nil, err
	}
	if len(u.credentials) == 0 {
		return nil, nil, ErrNoFactor
	}
	rp, err := i.relyingParty(ctx, workspace)
	if err != nil {
		return nil, nil, err
	}
	assertion, session, err := rp.BeginLogin(u)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to start the assertion: %w", err)
	}
	options, err := json.Marshal(assertion.Response)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to encode the assertion options: %w", err)
	}
	return options, session, nil
}

// verifyAssertion checks an assertion (PublicKeyCredential in its W3C JSON
// form) against the session of its ceremony, and stores the key's new
// sign count. A key whose sign count went back (a clone) is refused.
func (i *Instance) verifyAssertion(
	ctx context.Context,
	user types.IDV7,
	workspace types.NullIDV7,
	session webauthn.SessionData,
	assertion []byte,
) error {
	if err := i.checkKind(ctx, KindWebAuthn); err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(assertion)
	if err != nil {
		return ErrInvalidCode
	}
	rp, err := i.relyingParty(ctx, workspace)
	if err != nil {
		return err
	}
	u, ids, err := i.webauthnUser(ctx, user, "")
	if err != nil {
		return err
	}
	used, err := rp.ValidateLogin(u, session, parsed)
	if err != nil {
		i.logger.Info("refused a security key", zap.String("user", user.String()), zap.Error(err))
		return ErrInvalidCode
	}
	if used.Authenticator.CloneWarning {
		i.logger.Warn("a security key's sign count went back: refused", zap.String("user", user.String()))
		return ErrInvalidCode
	}
	record, err := json.Marshal(used)
	if err != nil {
		return fmt.Errorf("failed to encode the credential: %w", err)
	}
	if _, err = i.db.Write().GetRepository().UseMFAFactorWebAuthn(ctx, &repository.UseMFAFactorWebAuthnParams{
		Credential: record,
		ID:         ids[string(used.ID)],
	}); err != nil {
		return db.Error(err)
	}
	return nil
}

// webauthnUser reads the security keys of a user, with the factor id of
// each, by credential id.
func (i *Instance) webauthnUser(
	ctx context.Context,
	user types.IDV7,
	name string,
) (*webauthnUser, map[string]types.IDV7, error) {
	rows, err := i.db.Read().GetRepository().SelectMFAFactorsByUser(ctx, user)
	if err != nil {
		return nil, nil, db.Error(err)
	}
	if name == "" {
		name = user.String()
	}
	u := &webauthnUser{id: user, name: name}
	ids := map[string]types.IDV7{}
	for _, row := range rows {
		if row.Kind != KindWebAuthn || len(row.WebauthnCredential) == 0 {
			continue
		}
		var c webauthn.Credential
		if err = json.Unmarshal(row.WebauthnCredential, &c); err != nil {
			i.logger.Warn("failed to read a security key", zap.String("factor", row.ID.String()), zap.Error(err))
			continue
		}
		u.credentials = append(u.credentials, c)
		ids[string(c.ID)] = row.ID
	}
	return u, ids, nil
}

// relyingParty is the WebAuthn relying party of an address: its ID is the
// instance's domain, so that a key works on every workspace, and the only
// origin it accepts is the workspace's address (the instance's without a
// workspace).
func (i *Instance) relyingParty(ctx context.Context, workspace types.NullIDV7) (*webauthn.WebAuthn, error) {
	domain, err := i.settings.GetString(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return nil, fmt.Errorf("failed to read the app domain: %w", err)
	}
	origin, err := i.workspaces.BuildLink(ctx, workspace, "/")
	if err != nil {
		return nil, fmt.Errorf("failed to build the address: %w", err)
	}
	rp, err := webauthn.New(&webauthn.Config{
		RPID:          rpID(domain),
		RPDisplayName: domain,
		RPOrigins:     []string{strings.TrimSuffix(origin, "/")},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set up WebAuthn: %w", err)
	}
	return rp, nil
}

// keepWebAuthn keeps a pending ceremony for ten minutes, returning the
// ceremony that finds it under key.
func (i *Instance) keepWebAuthn(ctx context.Context, key func(string) string, pending pendingWebAuthn) (string, error) {
	ceremony, err := randomToken()
	if err != nil {
		return "", err
	}
	if err = i.store.Set(ctx, key(ceremony), pending, enrollmentTTL); err != nil {
		return "", fmt.Errorf("failed to keep the ceremony: %w", err)
	}
	return ceremony, nil
}

// rpID is the WebAuthn relying party ID of the instance's domain: its host,
// without a port.
func rpID(domain string) string {
	if host, _, err := net.SplitHostPort(domain); err == nil {
		return host
	}
	return domain
}

func assertionKey(ceremony string) string {
	return "mfa_assertion:" + hashToken(ceremony)
}
