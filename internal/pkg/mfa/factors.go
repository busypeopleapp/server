package mfa

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/sealed"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// Kinds of second factors, and of what passes a challenge.
const (
	// KindTOTP is an authenticator app.
	KindTOTP = "totp"
	// KindWebAuthn is a security key or a passkey.
	KindWebAuthn = "webauthn"
	// KindRecoveryCode is a single-use recovery code; not a factor of its
	// own, it passes a challenge in place of one.
	KindRecoveryCode = "recovery_code"
)

var (
	// ErrKindDisabled is returned when the instance turned off a kind of
	// factor.
	ErrKindDisabled = errors.New("this kind of second factor is turned off")
	// ErrNoSuchEnrollment is returned for an unknown or expired enrollment.
	ErrNoSuchEnrollment = errors.New("unknown or expired enrollment")
	// ErrInvalidCode is returned for a code that matches no factor.
	ErrInvalidCode = errors.New("invalid code")
	// ErrNoSuchFactor is returned for a factor the user does not have.
	ErrNoSuchFactor = errors.New("no such second factor")
	// ErrNoFactor is returned when the user has no second factor.
	ErrNoFactor = errors.New("no second factor")
)

// MaxFactorName is the longest name of a factor.
const MaxFactorName = 64

// enrollmentTTL is how long an enrollment waits for its confirmation.
const enrollmentTTL = 10 * time.Minute

// Factor is a second factor of a user.
type Factor struct {
	ID       types.IDV7
	Kind     string
	Name     string
	Created  time.Time
	LastUsed *time.Time
}

// Enrollment is an authenticator app being added: the user scans URI (or
// types Secret), then confirms with a code.
type Enrollment struct {
	// Ceremony identifies the enrollment at its confirmation.
	Ceremony string
	URI      string
	Secret   string
	Expires  time.Time
}

// pendingTOTP is an enrollment waiting in the cache.
type pendingTOTP struct {
	User   types.IDV7 `json:"user"`
	Secret string     `json:"secret"` // sealed
}

// StartTOTP starts adding an authenticator app for a user, whose email
// names the account in the app. It is confirmed by [Instance.ConfirmTOTP]
// within ten minutes.
func (i *Instance) StartTOTP(ctx context.Context, user types.IDV7, email string) (Enrollment, error) {
	if err := i.checkKind(ctx, KindTOTP); err != nil {
		return Enrollment{}, err
	}
	secret, err := NewTOTPSecret()
	if err != nil {
		return Enrollment{}, err
	}
	sealedSecret, err := sealed.Seal(i.key, secret)
	if err != nil {
		return Enrollment{}, err
	}
	ceremony, err := randomToken()
	if err != nil {
		return Enrollment{}, err
	}
	if err = i.store.Set(
		ctx,
		enrollmentKey(ceremony),
		pendingTOTP{User: user, Secret: sealedSecret},
		enrollmentTTL,
	); err != nil {
		return Enrollment{}, fmt.Errorf("failed to keep the enrollment: %w", err)
	}
	issuer, err := i.settings.GetString(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return Enrollment{}, fmt.Errorf("failed to read the app domain: %w", err)
	}
	return Enrollment{
		Ceremony: ceremony,
		URI:      TOTPURI(issuer, email, secret),
		Secret:   EncodeTOTPSecret(secret),
		Expires:  time.Now().Add(enrollmentTTL),
	}, nil
}

// ConfirmTOTP adds the authenticator app of an enrollment, once a code
// proves the user set it up, and tells them by mail. The first factor of a user comes with new
// recovery codes, returned once; nil otherwise.
func (i *Instance) ConfirmTOTP(
	ctx context.Context,
	user types.IDV7,
	ceremony, code, name string,
) (Factor, []string, error) {
	var pending pendingTOTP
	if err := i.store.Get(ctx, enrollmentKey(ceremony), &pending); err != nil || pending.User != user {
		return Factor{}, nil, ErrNoSuchEnrollment
	}
	secret, err := sealed.Open(i.key, pending.Secret)
	if err != nil {
		return Factor{}, nil, err
	}
	step, ok := MatchTOTP(secret, code, time.Now())
	if !ok {
		return Factor{}, nil, ErrInvalidCode
	}

	factor, codes, err := i.addFactor(ctx, user, func(q *repository.Queries) (*repository.UserMfaFactor, error) {
		return q.InsertMFAFactor(ctx, &repository.InsertMFAFactorParams{
			User:         user,
			Kind:         KindTOTP,
			Name:         factorName(name, KindTOTP),
			TotpSecret:   db.FromString(pending.Secret),
			TotpLastStep: step,
		})
	})
	if err != nil {
		return Factor{}, nil, err
	}
	i.store.Delete(ctx, enrollmentKey(ceremony))
	i.notifyAdded(ctx, user, types.NullIDV7{}, factor)
	return factor, codes, nil
}

// addFactor inserts a factor of a user in a transaction; the user's first
// factor comes with new recovery codes, returned once.
func (i *Instance) addFactor(
	ctx context.Context,
	user types.IDV7,
	insert func(q *repository.Queries) (*repository.UserMfaFactor, error),
) (Factor, []string, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return Factor{}, nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	count, err := q.CountMFAFactorsByUser(ctx, user)
	if err != nil {
		return Factor{}, nil, db.Error(err)
	}
	row, err := insert(q)
	if err != nil {
		return Factor{}, nil, db.Error(err)
	}
	var codes []string
	if count == 0 {
		if codes, err = i.newRecoveryCodes(ctx, user, tx[0]); err != nil {
			return Factor{}, nil, err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Factor{}, nil, err
	}
	return factorFromDB(row), codes, nil
}

// Factors lists the second factors of a user, oldest first.
func (i *Instance) Factors(ctx context.Context, user types.IDV7) ([]Factor, error) {
	rows, err := i.db.Read().GetRepository().SelectMFAFactorsByUser(ctx, user)
	if err != nil {
		return nil, db.Error(err)
	}
	factors := make([]Factor, 0, len(rows))
	for _, row := range rows {
		factors = append(factors, factorFromDB(row))
	}
	return factors, nil
}

// HasFactor tells whether a user has a second factor of a kind the
// instance allows.
func (i *Instance) HasFactor(ctx context.Context, user types.IDV7) (bool, error) {
	kinds, err := i.userKinds(ctx, user)
	return len(kinds) > 0, err
}

// DeleteFactor removes a second factor of a user, and tells them by mail.
// Removing the last one also drops their recovery codes and trusted
// browsers.
func (i *Instance) DeleteFactor(ctx context.Context, user, id types.IDV7) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	deleted, err := q.DeleteMFAFactor(ctx, &repository.DeleteMFAFactorParams{ID: id, User: user})
	if err != nil {
		return db.Error(err)
	}
	if len(deleted) == 0 {
		return ErrNoSuchFactor
	}
	left, err := q.CountMFAFactorsByUser(ctx, user)
	if err != nil {
		return db.Error(err)
	}
	if left == 0 {
		if err = q.DeleteRecoveryCodesByUser(ctx, user); err != nil {
			return db.Error(err)
		}
		if err = q.DeleteTrustedBrowsersByUser(ctx, user); err != nil {
			return db.Error(err)
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.notify(ctx, user, "factor_removed", func(usr users.User) (*mailing.Message, error) {
		return mails.MFAFactorRemoved(ctx, usr, types.NullIDV7{}, deleted[0])
	})
	return nil
}

// Verify checks a code of a user: an authenticator app's (each code works
// once) or a recovery code (used up). It returns [ErrInvalidCode] when the
// code matches nothing.
func (i *Instance) Verify(ctx context.Context, user types.IDV7, kind, code string) error {
	var ok bool
	var err error
	switch kind {
	case KindTOTP:
		if err = i.checkKind(ctx, KindTOTP); err != nil {
			return err
		}
		ok, err = i.verifyTOTP(ctx, user, code)
	case KindRecoveryCode:
		ok, err = i.useRecoveryCode(ctx, user, code)
	default:
		return ErrInvalidCode
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidCode
	}
	return nil
}

// verifyTOTP checks a code against each authenticator app of the user,
// accepting a time step once per factor.
func (i *Instance) verifyTOTP(ctx context.Context, user types.IDV7, code string) (bool, error) {
	rows, err := i.db.Read().GetRepository().SelectMFAFactorsByUser(ctx, user)
	if err != nil {
		return false, db.Error(err)
	}
	now := time.Now()
	for _, row := range rows {
		if row.Kind != KindTOTP || !row.TotpSecret.Valid {
			continue
		}
		secret, errOpen := sealed.Open(i.key, row.TotpSecret.String)
		if errOpen != nil {
			i.logger.Warn("failed to decrypt a TOTP secret", zap.String("factor", row.ID.String()), zap.Error(errOpen))
			continue
		}
		step, ok := MatchTOTP(secret, code, now)
		if !ok {
			continue
		}
		used, errUse := i.db.Write().GetRepository().UseMFAFactorTOTPStep(ctx, &repository.UseMFAFactorTOTPStepParams{
			Step: step,
			ID:   row.ID,
		})
		if errUse != nil {
			return false, db.Error(errUse)
		}
		return used > 0, nil
	}
	return false, nil
}

// userKinds lists the kinds of the factors a user has that the instance
// allows.
func (i *Instance) userKinds(ctx context.Context, user types.IDV7) ([]string, error) {
	factors, err := i.Factors(ctx, user)
	if err != nil {
		return nil, err
	}
	kinds := []string{}
	for _, f := range factors {
		if !slices.Contains(kinds, f.Kind) && i.checkKind(ctx, f.Kind) == nil {
			kinds = append(kinds, f.Kind)
		}
	}
	return kinds, nil
}

// checkKind returns [ErrKindDisabled] when the instance turned off a kind
// of factor.
func (i *Instance) checkKind(ctx context.Context, kind string) error {
	var key settings.Key
	switch kind {
	case KindTOTP:
		key = SettingTOTP
	case KindWebAuthn:
		key = SettingWebAuthn
	default:
		return ErrKindDisabled
	}
	on, err := i.settings.GetBool(ctx, SettingsCategory, key)
	if err != nil {
		return fmt.Errorf("failed to read the %s setting: %w", kind, err)
	}
	if !on {
		return ErrKindDisabled
	}
	return nil
}

func factorFromDB(row *repository.UserMfaFactor) Factor {
	return Factor{
		ID:       row.ID,
		Kind:     row.Kind,
		Name:     row.Name,
		Created:  row.Created,
		LastUsed: db.ToTimePTR(row.LastUsed),
	}
}

// factorName trims a factor's name, giving one of its kind when empty.
func factorName(name, kind string) string {
	name = strings.TrimSpace(name)
	if name == "" && kind == KindWebAuthn {
		return "Security key"
	}
	if name == "" {
		return "Authenticator app"
	}
	if r := []rune(name); len(r) > MaxFactorName {
		return string(r[:MaxFactorName])
	}
	return name
}

// randomToken returns 32 random bytes in base64url, for ceremonies,
// challenges and device tokens.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate a token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func enrollmentKey(ceremony string) string {
	return "mfa_enrollment:" + hashToken(ceremony)
}
