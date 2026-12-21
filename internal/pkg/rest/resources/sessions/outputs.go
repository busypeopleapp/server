package sessions

import (
	"context"
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// GetOutput is the response body for the session GET route.
type GetOutput struct {
	Session SessionOutput `json:"session"`
	User    UserOutput    `json:"user"`
}

// PostOutput is the response body of the sign-in routes: the session
// opened and its user (201), or the second factor it needs first (200).
type PostOutput struct {
	Session *SessionOutput `json:"session"          description:"The session opened; null when a second factor is needed first"`
	User    *UserOutput    `json:"user"             description:"The user signed in; null when a second factor is needed first"`
	MFA     *MFAOutput     `json:"mfa"              description:"The second factor to give at POST /sessions/mfa; null when the session is opened"`
	Device  *DeviceOutput  `json:"device,omitempty" description:"The browser's new device token, when it is trusted: keep it in place of the one sent"`
}

// AppOutput is a one-time code for the app.
type AppOutput struct {
	Code     string    `json:"code"               description:"One-time code: the app trades it with its PKCE verifier at POST /sessions (code and code_verifier); out of band, 12 characters of Crockford's base32 for the user to type"      validate:"required"`
	Redirect string    `json:"redirect,omitempty" description:"Where the browser goes to hand the code to the app: redirect_uri with code and state; absent out of band (urn:ietf:wg:oauth:2.0:oob), where the browser shows the code instead"`
	Expires  time.Time `json:"expires"            description:"When the code expires"                                                                                                                                                          validate:"required"`
}

// MFAOutput is a second factor a sign-in needs.
type MFAOutput struct {
	Challenge    string          `json:"challenge"     description:"Identifies the sign-in at POST /sessions/mfa"                                                                                  validate:"required"`
	Expires      time.Time       `json:"expires"       description:"When the challenge expires: sign in again then"                                                                                validate:"required"`
	AttemptsLeft int             `json:"attempts_left" description:"How many codes the challenge still takes"`
	Factors      []string        `json:"factors"       description:"What the user can answer with: totp, webauthn, recovery_code"                                                                  validate:"required"`
	Optional     bool            `json:"optional"      description:"Whether the user can skip it (factor skip)"`
	TrustDays    int64           `json:"trust_days"    description:"How many days trusting this browser skips the second factor; 0 hides the choice"`
	WebAuthn     json.RawMessage `json:"webauthn"      description:"With webauthn among the factors, the publicKey object of navigator.credentials.get (W3C JSON form, base64url); null otherwise"`
}

// AssertionOutput asks the browser for one of the user's security keys.
type AssertionOutput struct {
	Ceremony string          `json:"ceremony" description:"Identifies the assertion at POST /sessions/reauth"                            validate:"required"`
	Options  json.RawMessage `json:"options"  description:"The publicKey object of navigator.credentials.get (W3C JSON form, base64url)" validate:"required"`
	Expires  time.Time       `json:"expires"  description:"When the assertion expires"                                                   validate:"required"`
}

// DeviceOutput is the device token of a trusted browser.
type DeviceOutput struct {
	Token   string    `json:"token"   description:"Device token, sent as device_token at the next sign-ins in this workspace" validate:"required"`
	Expires time.Time `json:"expires" description:"When the browser stops skipping the second factor"                         validate:"required"`
}

// SessionOutput represents session information in API responses.
type SessionOutput struct {
	ID         types.IDV7  `json:"id"          description:"Identifier of the session"`
	Token      string      `json:"token"       description:"JWT token"`
	Expire     time.Time   `json:"expire"      description:"When the session expires"`
	Workspace  *types.IDV7 `json:"workspace"   description:"Workspace of the session"`
	Method     string      `json:"method"      description:"How the session was signed in: password, or a provider (google, apple, microsoft, linkedin, github)"`
	MethodName *string     `json:"method_name" description:"The provider's name (Google, ...), null for password"`
	Name       *string     `json:"name"        description:"The name the user gave the session (PATCH /sessions), null when none"`
	DeviceName *string     `json:"device_name" description:"The device's name as its app gave it (X-BusyPeople-Device), null when none; the session's own name is name"`
	// AuthenticatedAt is when the user last proved who they are.
	AuthenticatedAt time.Time `json:"authenticated_at" description:"When the user signed in, or last confirmed it was them (POST /sessions/reauth); a refresh keeps it"`
	MFA             bool      `json:"mfa"              description:"Whether the session passed a second factor (or a trusted browser)"`
	Restricted      *string   `json:"restricted"       description:"mfa_enrollment: the session only reaches the session routes and adding a second factor, until the user adds one; null otherwise"`
}

// UserOutput represents user information in API responses.
type UserOutput struct {
	ID            types.IDV7 `json:"id"`
	Email         string     `json:"email"          validate:"email"`
	InstanceAdmin bool       `json:"instance_admin"                  description:"User is instance administrator"`
	Active        bool       `json:"active"                          description:"User account is active"`
	HasPassword   bool       `json:"password"                        description:"User account has a password"`
	TimeZone      *string    `json:"time_zone"                       description:"IANA time zone of the user; null means the device's"`
	Locale        string     `json:"locale"                          description:"Language of what the server writes for the user (emails, calendar feeds)"`
}

func getUserOutput(usr users.User) UserOutput {
	return UserOutput{
		ID:            usr.ID(),
		Email:         usr.Email(),
		InstanceAdmin: usr.InstanceAdmin(),
		Active:        usr.Active(),
		HasPassword:   usr.HasPassword(),
		TimeZone:      usr.TimeZone(),
		Locale:        string(usr.Locale().Code()),
	}
}

// getSessionOutput is a session's output; name is its method's
// ([Resources.methodName]).
func getSessionOutput(sess repository.Session, token string, name *string) SessionOutput {
	res := SessionOutput{
		ID:         sess.ID,
		Token:      token,
		Expire:     sess.Expiration,
		Method:     sess.Method,
		MFA:        sess.Mfa,
		MethodName: name,
		Name:       db.ToStringPTR(sess.Name),
		DeviceName: db.ToStringPTR(sess.DeviceName),

		AuthenticatedAt: sess.AuthenticatedAt,
		Restricted:      db.ToStringPTR(sess.Restricted),
	}
	if sess.Workspace.Valid {
		res.Workspace = &sess.Workspace.IDV7
	}
	return res
}

// methodName is the name of a session's provider or connection, nil for a
// password.
func (r *Resources) methodName(ctx context.Context, method string) *string {
	name, ok := r.signin.MethodName(ctx, method)
	if !ok {
		return nil
	}
	return &name
}
