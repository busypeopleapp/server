package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidOneTimeToken is returned when a given one time token is invalid.
	ErrInvalidOneTimeToken = errors.New("invalid token")
	// ErrExpiredOneTimeToken is returned when a given one time token is expired.
	ErrExpiredOneTimeToken = errors.New("expired token")
	// ErrUsedOneTimeToken is returned when a given one time token is already used.
	ErrUsedOneTimeToken = errors.New("used token")
	// ErrUsageOneTimeToken is returned when a given one time token is for another usage.
	ErrUsageOneTimeToken = errors.New("invalid usage")
)

func generateOTT(token types.IDV7, secret string) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil,
		"%s:%s",
		token.String(),
		getOTTHash(token, secret),
	))
}

func parseOTT(tokenStr string, secret string) (types.IDV7, error) {
	rawStr, err := base64.RawURLEncoding.DecodeString(tokenStr)
	if err != nil {
		return types.IDV7{}, ErrInvalidOneTimeToken
	}

	parts := strings.SplitN(string(rawStr), ":", 2)
	if len(parts) != 2 {
		return types.IDV7{}, ErrInvalidOneTimeToken
	}

	token, err := types.NewIDV7(parts[0])
	if err != nil {
		return types.IDV7{}, ErrInvalidOneTimeToken
	}

	expectedHash := getOTTHash(token, secret)
	if !hmac.Equal([]byte(expectedHash), []byte(parts[1])) {
		return types.IDV7{}, ErrInvalidOneTimeToken
	}
	return token, nil
}

func getOTTHash(token types.IDV7, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(token.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

// GetOneTimeToken creates a one-time token for the given user and usage.
func (i *I) GetOneTimeToken(
	ctx context.Context,
	user types.IDV7,
	usage string,
	tx ...pgx.Tx,
) (string, time.Time, error) {
	if usage == "" || len(usage) > 255 {
		return "", time.Time{}, errors.New("usage must be a string with 1-255 characters")
	}

	secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsOneTimeTokenSecret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to get OTT secret: %w", err)
	}

	duration, err := i.settings.GetDuration(ctx, SettingsCategory, SettingsOneTimeTokenDuration)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to get OTT duration: %w", err)
	}

	token, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).InsertOTT(
		ctx,
		&repository.InsertOTTParams{
			User:      user,
			Usage:     usage,
			ExpiresAt: time.Now().Add(duration),
		},
	)
	if err != nil {
		i.logger.Warn("failed to create OTT", zap.Error(err))
		return "", time.Time{}, db.Error(err)
	}

	return generateOTT(token.ID, secret), time.Now().Add(duration), nil
}

// GetValidOneTimeToken returns the user's unused, unexpired token for the
// usage that expires last, or creates one like [I.GetOneTimeToken] when
// there is none. Sending it again keeps the links already sent working.
func (i *I) GetValidOneTimeToken(
	ctx context.Context,
	user types.IDV7,
	usage string,
	tx ...pgx.Tx,
) (string, time.Time, error) {
	token, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectValidOTT(ctx, &repository.SelectValidOTTParams{User: user, Usage: usage})
	if db.IsErrNotFound(err) {
		return i.GetOneTimeToken(ctx, user, usage, tx...)
	}
	if err != nil {
		i.logger.Warn("failed to get OTT", zap.Error(err))
		return "", time.Time{}, db.Error(err)
	}

	secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsOneTimeTokenSecret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to get OTT secret: %w", err)
	}
	return generateOTT(token.ID, secret), token.ExpiresAt, nil
}

// ParseOneTimeToken parses a one time token and returns the associated user.
// If setUsed is true and token is valid, the token will be marked as used.
func (i *I) ParseOneTimeToken(
	ctx context.Context,
	tokenStr string,
	usage string,
	setUsed bool,
	tx ...pgx.Tx,
) (users.User, error) {
	secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsOneTimeTokenSecret)
	if err != nil {
		return nil, fmt.Errorf("failed to get OTT secret: %w", err)
	}

	tokenID, err := parseOTT(tokenStr, secret)
	if err != nil {
		return nil, err
	}

	token, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectOTT(ctx, tokenID)
	if err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrExpiredOneTimeToken
		}
		i.logger.Warn("failed to get OTT", zap.Error(err))
		return nil, db.Error(err)
	}

	if token.ExpiresAt.Before(time.Now()) {
		return nil, ErrExpiredOneTimeToken
	}
	if token.UsedAt.Valid {
		return nil, ErrUsedOneTimeToken
	}
	if usage != token.Usage {
		return nil, ErrUsageOneTimeToken
	}

	if setUsed {
		err = repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
			UpdateOTTUsed(ctx, token.ID)
		if err != nil {
			i.logger.Warn("failed to set OTT as used", zap.Error(err))
			return nil, db.Error(err)
		}
	}

	return i.users.Get(ctx, token.User)
}
