package saas

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
)

var (
	// ErrDisabled is returned while no SaaS manages the instance: its
	// enabled setting is off, or its public keys setting is empty.
	ErrDisabled = errors.New("no SaaS manages this instance")
	// ErrInvalidToken is returned for a SaaS token that is missing,
	// malformed, not signed by one of the keys, for another instance,
	// expired, valid too long or already used.
	ErrInvalidToken = errors.New("invalid SaaS token")
)

const (
	// MaxTokenLifetime is how far ahead of now a SaaS token may expire.
	MaxTokenLifetime = time.Minute
	// TokenLeeway is the clock skew allowed between the SaaS and the
	// instance.
	TokenLeeway = 5 * time.Second
	// maxTokenIDLength is the longest token id (`jti`) accepted.
	maxTokenIDLength = 255
)

// Enabled tells whether a SaaS manages the instance: its enabled setting is
// on, and its public keys setting holds at least one key.
func (i *Instance) Enabled(ctx context.Context) (bool, error) {
	on, err := i.enabled(ctx)
	if err != nil || !on {
		return false, err
	}
	keys, err := i.publicKeys(ctx)
	if err != nil {
		return false, err
	}
	return len(keys) > 0, nil
}

// Verify checks a SaaS token: an EdDSA JWT signed by one of the public
// keys, for this instance (`aud`, its address), expiring (`exp`) at most
// [MaxTokenLifetime] ahead, with an id (`jti`) never used before; the id
// is then kept until the token expires. [ErrDisabled] while the enabled
// setting is off or there is no key, else [ErrInvalidToken] when the token
// is refused.
func (i *Instance) Verify(ctx context.Context, token string) error {
	on, err := i.enabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return ErrDisabled
	}
	keys, err := i.publicKeys(ctx)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return ErrDisabled
	}
	if token == "" {
		return fmt.Errorf("%w: missing", ErrInvalidToken)
	}
	audience, err := i.audience(ctx)
	if err != nil {
		return err
	}

	set := jwt.VerificationKeySet{Keys: make([]jwt.VerificationKey, 0, len(keys))}
	for _, k := range keys {
		set.Keys = append(set.Keys, k)
	}
	var claims jwt.RegisteredClaims
	if _, err = jwt.ParseWithClaims(
		token,
		&claims,
		func(*jwt.Token) (any, error) { return set, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithAudience(audience, audience+"/"),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(TokenLeeway),
	); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	expires := claims.ExpiresAt.Time
	if expires.After(time.Now().Add(MaxTokenLifetime + TokenLeeway)) {
		return fmt.Errorf("%w: expires more than %s ahead", ErrInvalidToken, MaxTokenLifetime)
	}
	if claims.ID == "" || len(claims.ID) > maxTokenIDLength {
		return fmt.Errorf("%w: missing or too long id", ErrInvalidToken)
	}

	inserted, err := i.db.Write().GetRepository().InsertSaaSToken(ctx, &repository.InsertSaaSTokenParams{
		Jti:       claims.ID,
		ExpiresAt: expires.Add(TokenLeeway),
	})
	if err != nil {
		i.logger.Warn("failed to record a SaaS token id", zap.Error(err))
		return db.Error(err)
	}
	if inserted == 0 {
		return fmt.Errorf("%w: already used", ErrInvalidToken)
	}
	return nil
}

// audience is the address of the instance, the audience of its tokens:
// `<scheme>://<domain>`.
func (i *Instance) audience(ctx context.Context) (string, error) {
	insecure, err := i.settings.GetBool(ctx, settings.CommonCategory, settings.CommonInsecureMode)
	if err != nil {
		return "", fmt.Errorf("failed to read the insecure mode setting: %w", err)
	}
	domain, err := i.settings.GetString(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return "", fmt.Errorf("failed to read the app domain setting: %w", err)
	}
	scheme := "https://"
	if insecure {
		scheme = "http://"
	}
	return scheme + strings.TrimSuffix(domain, "/"), nil
}
