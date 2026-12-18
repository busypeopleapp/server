package mfa

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	mfaPkg "busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

// Auth lifts a session's enrollment restriction once a factor is added.
type Auth interface {
	MFAPassed(ctx context.Context, sessionID types.IDV7, tx ...pgx.Tx) (*repository.Session, error)
}

// MFA manages the users' second factors.
type MFA interface {
	Factors(ctx context.Context, user types.IDV7) ([]mfaPkg.Factor, error)
	RecoveryCodesLeft(ctx context.Context, user types.IDV7) (int64, error)
	TrustedBrowsers(ctx context.Context, user types.IDV7) ([]mfaPkg.TrustedBrowser, error)
	Enabled(ctx context.Context) (bool, error)
	StartTOTP(ctx context.Context, user types.IDV7, email string) (mfaPkg.Enrollment, error)
	ConfirmTOTP(ctx context.Context, user types.IDV7, ceremony, code, name string) (mfaPkg.Factor, []string, error)
	StartWebAuthn(
		ctx context.Context,
		user types.IDV7,
		email string,
		workspace types.NullIDV7,
	) (mfaPkg.WebAuthnEnrollment, error)
	ConfirmWebAuthn(
		ctx context.Context,
		user types.IDV7,
		ceremony, name string,
		credential []byte,
	) (mfaPkg.Factor, []string, error)
	EnabledKinds(ctx context.Context) ([]string, error)
	DeleteFactor(ctx context.Context, user, id types.IDV7) error
	NewRecoveryCodes(ctx context.Context, user types.IDV7) ([]string, error)
	DeleteTrustedBrowser(ctx context.Context, user, id types.IDV7) error
	Reset(ctx context.Context, user, admin types.IDV7) error
}
