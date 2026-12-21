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

	Email        string         `json:"email,omitempty"         validate:"required_without=Code,omitempty,email" transform:"lowercase,trimSpaces" description:"With password: the user's email"`
	Password     string         `json:"password,omitempty"      validate:"required_without=Code"                                                  description:"With email: the user's password"`
	Code         string         `json:"code,omitempty"          validate:"max=128"                                                                description:"Instead of email and password: the one-time code a sign-in at a provider handed the web app's /auth/callback"`
	CodeVerifier string         `json:"code_verifier,omitempty" validate:"max=128"                                                                description:"With code, for a desktop, mobile or command line app: the PKCE verifier of the challenge given to POST /sessions/app. The session opened is always a long one"`
	Connection   types.NullIDV7 `json:"connection,omitzero"                                                                                       description:"With email and password, in a workspace: the LDAP identity provider to sign in at; without it, the workspace's LDAP identity providers are tried when the email is on one of its verified domains, then the account's password"`
	Long         bool           `json:"long,omitempty"                                                                                            description:"create a long session"`
	DeviceToken  string         `json:"device_token,omitempty"  validate:"max=128"                                                                description:"Device token of a browser trusted in this workspace: it skips the second factor while trusted"`
	UserAgent    string         `                               validate:"max=1024"                                                               description:"The browser's user agent: names the session in the user's sessions list"                                                                                                                                                                                               header:"User-Agent"`
	Client       string         `                                                                                                                 description:"What the client is, as <kind>/<version>: web, desktop, android, iphone, ipad or cli, then its version (web/1.2.3, desktop/dev). Read at sign-in only, to name the session; an unknown kind is kept as unknown"                                                         header:"X-BusyPeople-Client"`
	Device       string         `                                                                                                                 description:"The name of the device the app runs on, as the user set it in their system (Julien's MacBook Pro), in UTF-8, percent-encoded when not ASCII. Names the session's device (device_name) beside its own name; cleaned and cut at 64 characters, never refused. Apps only" header:"X-BusyPeople-Device"`
}

// PostMFAInput answers the second factor a sign-in asked for.
type PostMFAInput struct {
	auth.MaybeAuthenticatedUser

	Challenge    string          `json:"challenge"               validate:"required,max=128"                                description:"challenge of the sign-in's mfa answer"`
	Factor       string          `json:"factor"                  validate:"required,oneof=totp webauthn recovery_code skip" description:"What answers it: totp (a code of an authenticator app), webauthn (a security key), recovery_code, or skip when the challenge is optional"`
	Code         string          `json:"code,omitempty"          validate:"max=32"                                          description:"The code, for totp and recovery_code"`
	Assertion    json.RawMessage `json:"assertion,omitempty"                                                                description:"For webauthn, the PublicKeyCredential navigator.credentials.get gave for the challenge's webauthn options, in its W3C JSON form (toJSON)"`
	TrustBrowser bool            `json:"trust_browser,omitempty"                                                            description:"Trust this browser in the workspace: the answer carries its device token"`
	UserAgent    string          `                               validate:"max=1024"                                        description:"Names the trusted browser and the session in the user's lists"                                                                                                                                                                                                         header:"User-Agent"`
	Client       string          `                                                                                          description:"What the client is, as <kind>/<version> (see POST /sessions)"                                                                                                                                                                                                          header:"X-BusyPeople-Client"`
	Device       string          `                                                                                          description:"The name of the device the app runs on, as the user set it in their system (Julien's MacBook Pro), in UTF-8, percent-encoded when not ASCII. Names the session's device (device_name) beside its own name; cleaned and cut at 64 characters, never refused. Apps only" header:"X-BusyPeople-Device"`
}

// PostReauthInput confirms it is the user, for changes that need a recent
// sign-in.
type PostReauthInput struct {
	auth.AuthenticatedUser

	Password     string          `json:"password,omitempty"      validate:"required_without_all=Code Assertion SignInCode,max=1024"    description:"The user's password"`
	Code         string          `json:"code,omitempty"          validate:"required_without_all=Password Assertion SignInCode,max=128" description:"A code of the user's authenticator app; with code_verifier, in a desktop, mobile or command line app, the one-time code of POST /sessions/app with intent reauth"`
	CodeVerifier string          `json:"code_verifier,omitempty" validate:"max=128"                                                    description:"With code, in a desktop, mobile or command line app: the PKCE verifier of the challenge given to POST /sessions/app with intent reauth. The app's session then counts as a recent sign-in from when the browser confirmed it was the user"`
	SignInCode   string          `json:"signin_code,omitempty"   validate:"max=128"                                                    description:"The one-time code a re-authentication at a provider handed the web app's /auth/callback (POST /auth/{provider}/link with intent reauth)"`
	Ceremony     string          `json:"ceremony,omitempty"      validate:"required_with=Assertion,max=128"                            description:"With assertion: the ceremony of POST /sessions/reauth/options"`
	Assertion    json.RawMessage `json:"assertion,omitempty"                                                                           description:"The PublicKeyCredential navigator.credentials.get gave for the options of POST /sessions/reauth/options, in its W3C JSON form (toJSON)"`
}

// PostReauthOptionsInput asks for the options of a confirmation with a
// security key.
type PostReauthOptionsInput struct {
	auth.AuthenticatedUser
}

// RefreshGetInput is the input for GET session route.
type RefreshGetInput struct {
	auth.AuthenticatedUser

	Device string `description:"The name of the device the app runs on (see POST /sessions): replaces the session's device_name when given; without it the name stays as it is" header:"X-BusyPeople-Device"`
}

// PostAppInput hands the browser's sign-in to the app.
type PostAppInput struct {
	auth.AuthenticatedUser

	Challenge       string `json:"code_challenge"        validate:"required,len=43"               description:"The app's PKCE challenge: the unpadded base64url of the SHA-256 of its verifier"`
	ChallengeMethod string `json:"code_challenge_method" validate:"required,eq=S256"              description:"How the challenge was made: S256 only"`
	Redirect        string `json:"redirect_uri"          validate:"required,max=128"              description:"Where the app takes the code: busypeople://auth/callback, or its loopback server http://127.0.0.1:<port>/callback (or [::1]); or urn:ietf:wg:oauth:2.0:oob for an app that cannot take it, whose user types the code the browser shows"`
	State           string `json:"state"                 validate:"required,max=256"              description:"The app's state, given back with the code"`
	Intent          string `json:"intent,omitempty"      validate:"omitempty,oneof=signin reauth" description:"What the code is for: signin (the default) opens the app's session at POST /sessions; reauth confirms it is the user in the app, at POST /sessions/reauth, and needs the caller's session to have confirmed it recently (RecentAuthRequired otherwise)"`
}
