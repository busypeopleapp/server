package sessions

import (
	"encoding/json"

	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/pkg/types"
)

// HeadInput is the input for the HEAD session route.
type HeadInput struct {
	auth.MaybeAuthenticatedUser
}

// GetInput is the input for the GET session route.
type GetInput struct {
	auth.MaybeAuthenticatedUser
}

// PatchInput names the caller's current session.
type PatchInput struct {
	auth.AuthenticatedUser

	Name string `json:"name" validate:"max=64" transform:"trimSpaces" description:"Name of the session, to tell it apart in the sessions list (64 characters at most); empty or null clears it"`
}

// DeleteInput is the input for the DELETE session route.
type DeleteInput struct {
	auth.MaybeAuthenticatedUser
}

// PostInput is the input for the POST session route.
type PostInput struct {
	auth.MaybeAuthenticatedUser
	workspace.OptionalWorkspace

	Email       string         `json:"email,omitempty"        validate:"required_without=Code,omitempty,email" transform:"lowercase,trimSpaces" description:"With password: the user's email"`
	Password    string         `json:"password,omitempty"     validate:"required_without=Code"                                                  description:"With email: the user's password"`
	Code        string         `json:"code,omitempty"         validate:"max=128"                                                                description:"Instead of email and password: the one-time code a sign-in at a provider handed the web app's /auth/callback"`
	Connection  types.NullIDV7 `json:"connection,omitzero"                                                                                      description:"With email and password, in a workspace: the LDAP identity provider to sign in at; without it, the workspace's LDAP identity providers are tried when the email is on one of its verified domains, then the account's password"`
	Long        bool           `json:"long,omitempty"                                                                                           description:"create a long session"`
	DeviceToken string         `json:"device_token,omitempty" validate:"max=128"                                                                description:"Device token of a browser trusted in this workspace: it skips the second factor while trusted"`
	UserAgent   string         `                              validate:"max=1024"                                                               description:"The browser's user agent: names the session in the user's sessions list"                                                                                                                                                        header:"User-Agent"`
	Client      string         `                                                                                                                description:"What the client is, as <kind>/<version>: web, desktop, android, iphone or ipad, then its version (web/1.2.3, desktop/dev). Read at sign-in only, to name the session; an unknown kind is kept as unknown"                       header:"X-BusyPeople-Client"`
}

// PostMFAInput answers the second factor a sign-in asked for.
type PostMFAInput struct {
	auth.MaybeAuthenticatedUser

	Challenge    string          `json:"challenge"               validate:"required,max=128"                                description:"challenge of the sign-in's mfa answer"`
	Factor       string          `json:"factor"                  validate:"required,oneof=totp webauthn recovery_code skip" description:"What answers it: totp (a code of an authenticator app), webauthn (a security key), recovery_code, or skip when the challenge is optional"`
	Code         string          `json:"code,omitempty"          validate:"max=32"                                          description:"The code, for totp and recovery_code"`
	Assertion    json.RawMessage `json:"assertion,omitempty"                                                                description:"For webauthn, the PublicKeyCredential navigator.credentials.get gave for the challenge's webauthn options, in its W3C JSON form (toJSON)"`
	TrustBrowser bool            `json:"trust_browser,omitempty"                                                            description:"Trust this browser in the workspace: the answer carries its device token"`
	UserAgent    string          `                               validate:"max=1024"                                        description:"Names the trusted browser and the session in the user's lists"                                                                            header:"User-Agent"`
	Client       string          `                                                                                          description:"What the client is, as <kind>/<version> (see POST /sessions)"                                                                             header:"X-BusyPeople-Client"`
}

// PostReauthInput confirms it is the user, for changes that need a recent
// sign-in.
type PostReauthInput struct {
	auth.AuthenticatedUser

	Password   string          `json:"password,omitempty"    validate:"required_without_all=Code Assertion SignInCode,max=1024"   description:"The user's password"`
	Code       string          `json:"code,omitempty"        validate:"required_without_all=Password Assertion SignInCode,max=32" description:"A code of the user's authenticator app"`
	SignInCode string          `json:"signin_code,omitempty" validate:"max=128"                                                   description:"The one-time code a re-authentication at a provider handed the web app's /auth/callback (POST /auth/{provider}/link with intent reauth)"`
	Ceremony   string          `json:"ceremony,omitempty"    validate:"required_with=Assertion,max=128"                           description:"With assertion: the ceremony of POST /sessions/reauth/options"`
	Assertion  json.RawMessage `json:"assertion,omitempty"                                                                        description:"The PublicKeyCredential navigator.credentials.get gave for the options of POST /sessions/reauth/options, in its W3C JSON form (toJSON)"`
}

// PostReauthOptionsInput asks for the options of a confirmation with a
// security key.
type PostReauthOptionsInput struct {
	auth.AuthenticatedUser
}

// RefreshGetInput is the input for GET session route.
type RefreshGetInput struct {
	auth.AuthenticatedUser
}
