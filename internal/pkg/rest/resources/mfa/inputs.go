package mfa

import (
	"encoding/json"

	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/pkg/types"
)

// GetInput lists the caller's second factors.
type GetInput struct {
	auth.AuthenticatedUser
}

// PostTOTPInput starts adding an authenticator app.
type PostTOTPInput struct {
	auth.AuthenticatedUser
}

// PostTOTPConfirmInput confirms an authenticator app with a code.
type PostTOTPConfirmInput struct {
	auth.AuthenticatedUser

	Ceremony string `json:"ceremony"       validate:"required,max=128" description:"ceremony of POST /users/me/mfa/totp"`
	Code     string `json:"code"           validate:"required,max=16"  description:"A code the app shows"`
	Name     string `json:"name,omitempty" validate:"max=64"           description:"Name of the factor in the user's list (default: Authenticator app)"`
}

// PostWebAuthnOptionsInput starts adding a security key or passkey.
type PostWebAuthnOptionsInput struct {
	auth.AuthenticatedUser
}

// PostWebAuthnInput adds a security key or passkey from the credential the
// browser created.
type PostWebAuthnInput struct {
	auth.AuthenticatedUser

	Ceremony   string          `json:"ceremony"       validate:"required,max=128" description:"ceremony of POST /users/me/mfa/webauthn/options"`
	Name       string          `json:"name,omitempty" validate:"max=64"           description:"Name of the factor in the user's list (default: Security key)"`
	Credential json.RawMessage `json:"credential"     validate:"required"         description:"The PublicKeyCredential navigator.credentials.create gave, in its W3C JSON form (toJSON)"`
}

// DeleteFactorInput removes a second factor of the caller.
type DeleteFactorInput struct {
	auth.AuthenticatedUser

	ID types.IDV7 `path:"factor_id" description:"Identifier of the factor"`
}

// PostRecoveryCodesInput replaces the caller's recovery codes.
type PostRecoveryCodesInput struct {
	auth.AuthenticatedUser
}

// DeleteTrustedBrowserInput stops trusting a browser of the caller.
type DeleteTrustedBrowserInput struct {
	auth.AuthenticatedUser

	ID types.IDV7 `path:"browser_id" description:"Identifier of the trusted browser"`
}

// DeleteResetInput removes every second factor of a user.
type DeleteResetInput struct {
	auth.AuthenticatedInstanceAdmin

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}
