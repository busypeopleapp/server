package mfa

import (
	"encoding/json"
	"time"

	mfaPkg "busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

// GetOutput lists the caller's second factors.
type GetOutput struct {
	Enabled           bool                   `json:"enabled"             description:"Whether the instance lets users add a second factor"`
	Kinds             []string               `json:"kinds"               description:"The kinds of factor users can add: totp, webauthn"           validate:"required"`
	Factors           []FactorOutput         `json:"factors"             description:"Second factors, oldest first"                                validate:"required"`
	RecoveryCodesLeft int64                  `json:"recovery_codes_left" description:"Recovery codes not used yet"`
	TrustedBrowsers   []TrustedBrowserOutput `json:"trusted_browsers"    description:"Browsers trusted to skip the second factor, last used first" validate:"required"`
}

// FactorOutput is a second factor.
type FactorOutput struct {
	ID       types.IDV7 `json:"id"        validate:"required"`
	Kind     string     `json:"kind"      validate:"required" description:"totp or webauthn"`
	Name     string     `json:"name"      validate:"required"`
	Created  time.Time  `json:"created"   validate:"required"`
	LastUsed *time.Time `json:"last_used"`
}

// TrustedBrowserOutput is a browser trusted in a workspace.
type TrustedBrowserOutput struct {
	ID        types.IDV7 `json:"id"         validate:"required"`
	Workspace types.IDV7 `json:"workspace"  validate:"required" description:"Workspace it is trusted in"`
	UserAgent string     `json:"user_agent"                     description:"The browser's user agent when it was trusted"`
	Created   time.Time  `json:"created"    validate:"required"`
	LastUsed  time.Time  `json:"last_used"  validate:"required"`
	Expires   time.Time  `json:"expires"    validate:"required" description:"When it stops skipping the second factor"`
}

// EnrollmentOutput is an authenticator app being added.
type EnrollmentOutput struct {
	Ceremony string    `json:"ceremony" description:"Identifies the enrollment at its confirmation"        validate:"required"`
	URI      string    `json:"uri"      description:"otpauth:// URI to show as a QR code"                  validate:"required"`
	Secret   string    `json:"secret"   description:"The secret, base32, for typing it into the app"       validate:"required"`
	Expires  time.Time `json:"expires"  description:"When the enrollment expires without its confirmation" validate:"required"`
}

// WebAuthnOptionsOutput is a security key or passkey being added.
type WebAuthnOptionsOutput struct {
	Ceremony string          `json:"ceremony" description:"Identifies the enrollment at POST /users/me/mfa/webauthn"                        validate:"required"`
	Options  json.RawMessage `json:"options"  description:"The publicKey object of navigator.credentials.create (W3C JSON form, base64url)" validate:"required"`
	Expires  time.Time       `json:"expires"  description:"When the enrollment expires"                                                     validate:"required"`
}

// ConfirmOutput is a second factor added.
type ConfirmOutput struct {
	Factor        FactorOutput `json:"factor"         validate:"required"`
	RecoveryCodes []string     `json:"recovery_codes"                     description:"New recovery codes, shown once: only with the first factor, null otherwise"`
}

// RecoveryCodesOutput is a new set of recovery codes.
type RecoveryCodesOutput struct {
	RecoveryCodes []string `json:"recovery_codes" description:"The new recovery codes, shown once: the old ones no longer work" validate:"required"`
}

func getFactorOutput(f mfaPkg.Factor) FactorOutput {
	return FactorOutput{ID: f.ID, Kind: f.Kind, Name: f.Name, Created: f.Created, LastUsed: f.LastUsed}
}

func getTrustedBrowserOutput(b mfaPkg.TrustedBrowser) TrustedBrowserOutput {
	return TrustedBrowserOutput{
		ID:        b.ID,
		Workspace: b.Workspace,
		UserAgent: b.UserAgent,
		Created:   b.Created,
		LastUsed:  b.LastUsed,
		Expires:   b.Expires,
	}
}
