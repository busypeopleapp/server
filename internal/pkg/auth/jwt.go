package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Token constants for JWT claims.
const (
	TokenIssuer  = "BusyPeople"
	TokenSubject = "BusyPeople session"
)

var (
	// ErrTokenInvalid is returned when a given token is not valid.
	ErrTokenInvalid = errors.New("token is not valid")
	// ErrTokenDate is returned when a given token is expired or not valid yet.
	ErrTokenDate = errors.New("token is expired")
)

// ParseToken parses a JWT token and returns the session and the user associated to.
func (i *I) ParseToken(ctx context.Context, tokenStr string) (*repository.Session, error) {
	var tok *jwt.RegisteredClaims

	secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsJWTSecret)
	if err != nil {
		return nil, fmt.Errorf("failed to get JWT secret: %w", err)
	}

	_, err = jwt.ParseWithClaims(tokenStr, &jwt.RegisteredClaims{}, func(token *jwt.Token) (any, error) {
		if token == nil {
			return nil, ErrTokenInvalid
		}
		if token.Claims == nil {
			return nil, ErrTokenInvalid
		}
		var ok bool
		tok, ok = token.Claims.(*jwt.RegisteredClaims)
		if !ok {
			return nil, ErrTokenInvalid
		}
		if tok.Issuer != TokenIssuer {
			return nil, ErrTokenInvalid
		}
		if tok.Subject != TokenSubject {
			return nil, ErrTokenInvalid
		}
		return []byte(secret), nil
	})

	switch {
	case errors.Is(err, jwt.ErrTokenMalformed) || errors.Is(err, jwt.ErrTokenSignatureInvalid):
		TokensRefusedTotal.Inc("malformed")
		return nil, ErrTokenInvalid
	case errors.Is(err, jwt.ErrTokenExpired) || errors.Is(err, jwt.ErrTokenNotValidYet):
		TokensRefusedTotal.Inc("expired")
		return nil, ErrTokenDate
	case err != nil:
		return nil, err
	}

	uid, err := types.NewIDV7(tok.ID)
	if err != nil {
		TokensRefusedTotal.Inc("malformed")
		return nil, fmt.Errorf("%w: invalid session id: %s", ErrTokenInvalid, err.Error())
	}

	sess, err := i.getSession(ctx, uid)
	if db.IsErrNotFound(err) {
		TokensRefusedTotal.Inc("unknown_session")
		return nil, fmt.Errorf("%w: session expired", ErrTokenDate)
	}
	if err != nil {
		return nil, err
	}
	if err = checkActive(sess, time.Now()); err != nil {
		return nil, err
	}
	return sess, nil
}

// CreateToken creates a JWT token for a given session.
func (i *I) CreateToken(ctx context.Context, session *repository.Session) (string, error) {
	secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsJWTSecret)
	if err != nil {
		return "", fmt.Errorf("failed to get JWT secret: %w", err)
	}
	claims := &jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(session.Expiration),
		ID:        session.ID.String(),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		Issuer:    TokenIssuer,
		NotBefore: jwt.NewNumericDate(time.Now()),
		Subject:   TokenSubject,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// checkActive refuses a session past its expiration: [SessionEndedError]
// with its reason when it was ended, [ErrTokenDate] when it expired.
func checkActive(sess *repository.Session, now time.Time) error {
	if sess.Expiration.After(now) {
		return nil
	}
	if reason, err := ParseEndReason(sess.EndReason.String); sess.EndReason.Valid && err == nil {
		TokensRefusedTotal.Inc("ended_session")
		return &SessionEndedError{Reason: reason}
	}
	TokensRefusedTotal.Inc("expired")
	return fmt.Errorf("%w: session expired", ErrTokenDate)
}
