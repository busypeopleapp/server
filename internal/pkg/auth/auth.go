// Package auth implements the authentication.
package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/alexedwards/argon2id"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
)

var (
	// ErrCredentialsMissing is returned when the credentials are missing or incomplete.
	ErrCredentialsMissing = errors.New("missing credentials")
	// ErrNoSuchUser is returned when the email address is not associated with a user.
	ErrNoSuchUser = errors.New("no such user")
	// ErrInvalidPassword is returned when the password is not valid.
	ErrInvalidPassword = errors.New("invalid password")
	// ErrUserNotValid is returned when the user has not validated its email address yet.
	ErrUserNotValid = errors.New("user has not validated its email address yet")
	// ErrUserTooManyFailedAttempts is returned when the user has too many consecutive failed authentications.
	ErrUserTooManyFailedAttempts = errors.New("user has too many failed authentications")
	// ErrInvalidSession is returned when a session is invalid.
	ErrInvalidSession = errors.New("session is not valid")
	// ErrNotValidatedYet is returned when a user has not validated its email
	// address yet and tries to sign in.
	ErrNotValidatedYet = errors.New("user is not validated yet")
)

const (
	// MaxFailedAttempts is the maximum number of consecutive failed authentication attempts allowed.
	// TODO: implement rate limiting / account lockout using this value.
	MaxFailedAttempts = 5
)

var argonParams = &argon2id.Params{
	Memory:      64 * 1024,
	Iterations:  1,
	Parallelism: 2,
	SaltLength:  16,
	KeyLength:   32,
}

// I is an auth instance.
type I struct {
	broker        Broker
	geoip         GeoIP
	cache         cachestore.Storer
	db            db.Handler
	logger        *zap.Logger
	settings      Settings
	users         Users
	stop          chan bool
	cleanerTicker *time.Ticker
}

// New creates a new auth instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	settings Settings,
	users Users,
	broker Broker,
	geoip GeoIP,
	cache cachestore.Storer,
	db db.Handler,
	logger *zap.Logger,
) *I {
	return &I{
		broker:   broker,
		geoip:    geoip,
		cache:    cache,
		db:       db,
		logger:   logger,
		settings: settings,
		users:    users,
		stop:     make(chan bool, 1),
	}
}

func (i *I) checkSecrets(ctx context.Context) error {
	secret, err := i.settings.GetString(ctx, SettingsCategory, SettingsJWTSecret)
	if err != nil {
		return err
	}
	if secret == "" {
		i.logger.Info("no JWT secret found, generating a new one")
		if err = i.settings.Set(ctx, SettingsCategory, SettingsJWTSecret, randSecret(64)); err != nil {
			return fmt.Errorf("failed to generate random JWT secret: %w", err)
		}
	}
	secret, err = i.settings.GetString(ctx, SettingsCategory, SettingsOneTimeTokenSecret)
	if err != nil {
		return err
	}
	if secret == "" {
		i.logger.Info("no OTT secret found, generating a new one")
		if err = i.settings.Set(ctx, SettingsCategory, SettingsOneTimeTokenSecret, randSecret(64)); err != nil {
			return fmt.Errorf("failed to generate random OTT secret: %w", err)
		}
	}
	return nil
}

const letterBytes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-$^=/&(§!ç)"

func randSecret(n int) string {
	const maxByte = byte(256 - (256 % len(letterBytes)))

	out := make([]byte, 0, n)
	buf := make([]byte, n+n/4)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			panic(fmt.Sprintf("failed to generate random secret: %v", err))
		}
		for _, b := range buf {
			if b >= maxByte {
				continue
			}
			out = append(out, letterBytes[int(b)%len(letterBytes)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out)
}
