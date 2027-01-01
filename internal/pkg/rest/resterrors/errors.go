// Package resterrors holds known rest errors.
package resterrors

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-http-utils/headers"
	"github.com/go-playground/validator/v10"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
)

// remember to update go/cmd/xgettext/main.go when adding here.
var (
	// REST_ERRORS_CONTEXT is the i18n context for the errors translations.
	//nolint:revive,staticcheck // Exception for xgettext
	REST_ERRORS_CONTEXT = "rest errors"
)

//go:generate bptool go-enum -t error_template.tpl --output-suffix=.enum --noprefix --values --no-iota

// ErrorType is a known error type.
// List is updated by updating the following comment with :
// ErrorCode    // Status_code: Message in english.
//
// Translation will be available with the REST_ERRORS_CONTEXT context on default domain.
/*
ENUM(
BadRequest 				// 400: Request is invalid
BadAuthentication		// 401: Bad authentication
SessionWrongWorkspace		// 401: This session was opened in another workspace: sign in again
SignInMethodRevoked		// 401: This workspace no longer allows this sign-in method: sign in again
EmailDomainNotAllowed	// 401: Your email address is not in a domain this workspace allows
AccountNotActivated		// 401: Your invitation is waiting: open the link in the invitation email to accept it
GuestCodeInvalid		// 401: This code is not valid
GuestSessionInvalid		// 401: Enter the code sent to your email address again
MfaRequired				// 401: This workspace requires a second factor: sign in again
MfaInvalid				// 401: This code is not valid
MfaChallengeExpired		// 401: This sign-in took too long: sign in again
SessionEnded			// 401: This session was signed out: sign in again
Forbidden       		// 403: Forbidden action
NotAllowedToManageBot	// 403: Only who started the call, or created its event, can manage its bot
PlanQuota   			// 403: Plan quota exceeded
PlanLimit   			// 403: Not included in the workspace's plan
OutsideWorkHours		// 403: Not allowed outside the workspace's working hours
WorkspaceReadOnly		// 403: The workspace is read-only: its members can only read
WorkspaceLocked			// 403: The workspace is locked
SaaSManaged				// 403: Managed by the SaaS that sells this instance: change it there
SaaSDisabled			// 403: The SaaS API is disabled on this instance
IntegrationsOff			// 403: Integrations are turned off
IntegrationScope		// 403: The integration's token does not allow this
GuestLinkUnavailable	// 403: This link is unavailable for now
GuestCannotApprove		// 403: You cannot approve this page
GuestAccessDisabled		// 403: Guest access is turned off
MfaEnrollmentRequired	// 403: Add a second factor to your account first
RecentAuthRequired		// 403: Confirm it is you first
NotInstanceAdmin		// 403: Only instance administrators can do this
LabelCategoryManagedByGroup	// 403: This label category belongs to the project's group: change it in the group
TaskStatusManagedByGroup	// 403: The project uses its group's task statuses: change them in the group
NotFound                // 404: Resource not found
GuestLinkInvalid		// 404: This link is not valid
RequestTimeout			// 408: Request timed out while reading
ClientClosedRequest		// 499: Client closed the request
Conflict       			// 409: Created resource would be in conflict with other resource
MemberIsAdmin			// 409: Remove the member's admin rights first
SelfAdmin				// 409: You cannot revoke your own admin rights
SelfDeactivation		// 409: You cannot disable your own account
LastAdmin				// 409: Name another admin of the workspace first
ProjectArchived			// 409: The project is archived: it is read-only until unarchived
ProjectMemberInherited	// 409: This member belongs to the project through its group: remove them from the group
ProjectAdminInherited	// 409: This admin right comes from the project's group: revoke it in the group
ProjectMoveConflicts	// 409: The project's labels conflict with the target group's: rename or merge them, then move again
ProjectFavoritesLimitReached	// 409: You already have the maximum number of favorite projects in this group: remove one first
ProjectNotInGroup		// 409: The project is in no project group
StaleSteps				// 409: The steps are not based on the latest version: fetch the missing steps and send them again
CollabReset				// 409: The document changed outside co-editing: reload it
ManagedByIntegration	// 409: This is an integration's bot: manage it from its integration
ManifestChanged			// 409: The manifest changed since it was shown: review it again
DomainTaken				// 409: Another workspace verified this domain
EventChanged			// 409: The event changed since it was read: read it again
PageChanged				// 409: The page changed since it was read: read it again
PageLiveEdited			// 409: Members are editing the page live and their latest changes are not saved yet: try again in a few minutes
GuestCallWaiting			// 409: Nobody from the workspace is in the call yet
GuestCallFull			// 409: The call is full
EventCallNotOpen			// 409: The call of this event is not open yet
EventClosed				// 409: The event no longer takes answers
ButtonOver				// 409: This button can no longer be used
BotUnavailable			// 409: This bot does not answer right now: try again later
FormOver				// 409: This form is over
BotAlreadyInCall		// 409: This call already has a bot
BotCannotJoinCalls		// 409: This member is not a bot that can join calls now
BotNotAllowedInThisCall	// 409: This call does not take bots
ConsentNotInCall		// 409: You are not in this call
CallNodeInUse			// 409: This call server is in use: drain it first
CallNodeNameUsed		// 409: Another call server has this name
CallNodeEmbedded		// 409: The built-in call server cannot be changed
CallTurnSecretSet		// 409: The TURN secret is set in the instance's settings: change it there
CallKeyRotating			// 409: This key is already being replaced: try again in a few minutes
GuestInvitationExpired	// 410: This invitation has expired
GuestInvitationRevoked	// 410: This invitation was cancelled
EventCallOver			// 410: The call of this event is over
GuestCallEnded			// 410: This call has ended
BotInvitationExpired	// 410: The invitation to this call has expired
ConsentBotGone			// 410: This bot is no longer in the call
GuestCodeExpired		// 410: This code no longer works: ask for another one
ExpiredOTT   			// 410: One time token is expired or already used
Gone       				// 410: Resource is no longer available
PayloadTooLarge			// 413: Uploaded content is too large
UnsupportedMediaType	// 415: Media type is not accepted
RangeNotSatisfiable 	// 416: Requested range for pagination is not satisfiable
UnparseableRequest 		// 422: Request body is unparseable (invalid JSON)
InvalidRequest			// 422: Request parameters are invalid
InvalidDocumentContent	// 422: The document content does not follow its schema
EventBotLimit			// 422: An event can have only one bot that joins calls
InvalidManifest			// 422: The integration's manifest is invalid
ManifestUnreachable		// 422: The integration's manifest could not be fetched
SelfExcluded			// 422: This change would lock you out of the workspace
MfaNotSetUp				// 422: Add a second factor to your own account first
PasswordOffRefused		// 422: Sign in with one of the workspace's identity providers before turning off passwords
LastSignInMethod		// 422: This is the last way to sign in to your account: add another one first
DomainNotVerified		// 422: The verification record of the domain was not found: check it, then try again
AppUpdateRequired		// 426: This app is too old for this instance: update it
RateLimit				// 429: Too many requests
GuestCodeTooManyAttempts	// 429: Too many wrong codes: ask for another one
GuestLimitMember		// 429: You invited too many people by email today
GuestLimitWorkspace		// 429: The workspace invited too many people by email today
MfaTooManyAttempts		// 429: Too many wrong codes: sign in again
Server					// 500: An internal server occurred, please try again later
NoMailing				// 501: Instance has disabled mailing, cannot perform operation
NoRealtime				// 501: Instance has disabled live updates (no cache store)
NoPDF					// 501: Instance has no PDF converter
NoRenderer				// 501: This instance cannot draw this kind of content
IntegrationSetupFailed	// 502: The integration could not be set up: try again later
ServerTimeout			// 503: Server timed out while generating the response
NoStorage				// 503: No storage backend is available to hold the content
NoMediaServer			// 503: No call server is available: try again in a few minutes
DirectoryUnavailable	// 503: The workspace's directory cannot be reached: try again later
).
*/
type ErrorType string

// Error is a rest error.
type Error struct {
	Type    ErrorType           `json:"type"              description:"Type of the error"                                                validate:"required"`
	Message string              `json:"message"           description:"Translated message describing the error"                          validate:"required"`
	Details []string            `json:"details,omitempty" description:"An optional list of details for the error"`
	Fields  map[string][]string `json:"fields,omitempty"  description:"An optional list of errors for each field when submitting a form"`
	// Data holds structured values of some errors.
	Data *ErrorData `json:"data,omitempty" description:"Structured values of some errors"`
}

// ErrorData holds the structured values of some errors.
type ErrorData struct {
	// AttemptsLeft is how many codes a second factor challenge still
	// accepts (MfaInvalid), or how many times a guest's code may still be
	// tried (GuestCodeInvalid).
	AttemptsLeft *int `json:"attempts_left,omitempty" description:"MfaInvalid, GuestCodeInvalid: how many codes are still accepted"`
	// RetryIn is the number of seconds to wait before trying again
	// (RateLimit, when a guest asks for a code or a member's invitation is
	// sent again).
	RetryIn *int `json:"retry_in,omitempty" description:"RateLimit, when asking for a guest's code or sending a member's invitation again: seconds to wait before trying again"`
	// OpensAt is when a call takes people (EventCallNotOpen).
	OpensAt *time.Time `json:"opens_at,omitempty" description:"EventCallNotOpen: when the call opens"`
	// Method is the sign-in method a workspace no longer allows
	// (SignInMethodRevoked).
	Method *string `json:"method,omitempty" description:"SignInMethodRevoked: the session's sign-in method, which the workspace no longer allows"`
	// EndReason is why a session ended (SessionEnded).
	EndReason *string `json:"end_reason,omitempty" description:"SessionEnded: why the session ended: signed_out (it signed itself out), ended_elsewhere (ended from another session), password_changed or password_reset (the other sessions were signed out with a password change or reset), ended_by_admin (an instance admin, or an admin of its workspace, signed it out), account_deactivated (an instance admin deactivated the account)" validate:"omitempty,oneof=signed_out ended_elsewhere password_changed password_reset ended_by_admin account_deactivated"`
	// AppKind and MinVersion are the kind of app refused, and the
	// minimum version of that kind (AppUpdateRequired).
	AppKind    *string `json:"app_kind,omitempty"    description:"AppUpdateRequired: the kind of app refused: desktop, android, iphone, ipad or cli"        validate:"omitempty,oneof=desktop android iphone ipad cli"`
	MinVersion *string `json:"min_version,omitempty" description:"AppUpdateRequired: the oldest version of that app the instance takes (major.minor.patch)"`
	// Calls and Devices are what a call server in use carries, Relays what a
	// TURN one does (CallNodeInUse).
	Calls   *int64 `json:"calls,omitempty"   description:"CallNodeInUse, for an SFU: its ongoing calls"`
	Devices *int64 `json:"devices,omitempty" description:"CallNodeInUse, for an SFU: the devices in its calls"`
	Relays  *int64 `json:"relays,omitempty"  description:"CallNodeInUse, for a TURN server: its open relays"`
	// Group is the project group a member, an admin right, a label
	// category or task statuses come from (ProjectMemberInherited,
	// ProjectAdminInherited, LabelCategoryManagedByGroup,
	// TaskStatusManagedByGroup).
	// Conflicts are the label conflicts stopping a project's move
	// (ProjectMoveConflicts).
	Conflicts []ErrorConflictData `json:"conflicts,omitempty" description:"ProjectMoveConflicts: every label conflict stopping the move"`
	Group     *ErrorGroupData     `json:"group,omitempty"     description:"ProjectMemberInherited, ProjectAdminInherited, LabelCategoryManagedByGroup, TaskStatusManagedByGroup: the project group the member, the admin right, the label category or the task statuses come from"`
	// InvalidFiles are the files a message, a page, a description or a
	// comment can't have, MaxFiles how many files a message may have at most
	// (InvalidRequest).
	InvalidFiles []string `json:"invalid_files,omitempty" description:"InvalidRequest: the identifiers of the files that this message, page, description or comment cannot have"`
	MaxFiles     *int64   `json:"max_files,omitempty"     description:"InvalidRequest, for a message with too many files: the most the workspace allows"`
}

// ErrorConflictData is a reason a project cannot move to another group
// (ProjectMoveConflicts).
type ErrorConflictData struct {
	Code  string   `json:"code"  description:"category_name_used, short_name_used, value_missing or single_value" validate:"required,oneof=category_name_used short_name_used value_missing single_value"`
	Names []string `json:"names" description:"The categories it is about, or category::value for value_missing"   validate:"required"`
}

// ErrorGroupData names a project group in an error.
type ErrorGroupData struct {
	ID   string `json:"id"   description:"Identifier of the project group" validate:"required"`
	Name string `json:"name" description:"Name of the project group"       validate:"required"`
}

// New creates a new rest error.
func New(typ ErrorType, details ...string) *Error {
	return &Error{
		Type:    typ,
		Message: typ.GetMessage(),
		Details: details,
	}
}

// NewFromValidateInput creates an error from a [validator.ValidationErrors].
func NewFromValidateInput(ctx context.Context, err error) *Error {
	loc := locale.Get(ctx)

	resterr := New(InvalidRequest, loc.Get("failed to validate values"))
	if ve, ok := errors.AsType[validator.ValidationErrors](err); ok {
		for _, fe := range ve {
			switch strings.ToLower(fe.Tag()) {
			case "required":
				resterr.FieldError(fe.Field(), loc.GetC("validation error", "This field is required"))
			case "email":
				resterr.FieldError(fe.Field(), loc.GetC("validation error", "Invalid email address"))
			case "min":
				handleMinValue(loc, resterr, fe)
			case "max":
				handleMaxValue(loc, resterr, fe)
			case "oneof":
				resterr.FieldError(
					fe.Field(),
					loc.GetC("validation error", "value must be one of: %s", strings.ReplaceAll(fe.Param(), " ", ", ")),
				)
			}
		}
	}

	return resterr
}

// Error implements [error].
func (e *Error) Error() string {
	return e.Type.GetMessage()
}

// FieldError adds an error for a field.
func (e *Error) FieldError(field, errorMessage string) {
	if e.Fields == nil {
		e.Fields = make(map[string][]string)
	}
	e.Fields[field] = append(e.Fields[field], errorMessage)
}

// WithRetryIn tells how many seconds to wait before trying again,
// returning the error.
func (e *Error) WithRetryIn(seconds int) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.RetryIn = &seconds
	return e
}

// WithAttemptsLeft tells how many codes a second factor challenge, or a
// guest's code, still accepts, returning the error.
func (e *Error) WithAttemptsLeft(n int) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.AttemptsLeft = &n
	return e
}

// WithMethod adds the sign-in method a workspace no longer allows
// (SignInMethodRevoked).
func (e *Error) WithMethod(method string) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.Method = &method
	return e
}

// WithGroup adds the project group a member, an admin right, a label
// category or task statuses come from (ProjectMemberInherited,
// ProjectAdminInherited, LabelCategoryManagedByGroup,
// TaskStatusManagedByGroup).
func (e *Error) WithGroup(id, name string) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.Group = &ErrorGroupData{ID: id, Name: name}
	return e
}

// WithConflicts adds the label conflicts stopping a project's move
// (ProjectMoveConflicts).
func (e *Error) WithConflicts(conflicts []ErrorConflictData) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.Conflicts = conflicts
	return e
}

// WithAppUpdate adds the kind of app refused and the minimum version of
// that kind (AppUpdateRequired).
func (e *Error) WithAppUpdate(kind, minVersion string) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.AppKind, e.Data.MinVersion = &kind, &minVersion
	return e
}

// WithCallLoad adds what a call server in use carries: calls and devices
// for an SFU, relays for a TURN server (CallNodeInUse).
func (e *Error) WithCallLoad(calls, devices, relays *int64) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.Calls, e.Data.Devices, e.Data.Relays = calls, devices, relays
	return e
}

// WithInvalidFiles names the files refused (InvalidRequest).
func (e *Error) WithInvalidFiles(ids []string) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.InvalidFiles = ids
	return e
}

// WithMaxFiles tells how many files a message may have at most
// (InvalidRequest).
func (e *Error) WithMaxFiles(n int64) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.MaxFiles = &n
	return e
}

// WithEndReason adds why a session ended (SessionEnded).
func (e *Error) WithEndReason(reason string) *Error {
	if e.Data == nil {
		e.Data = &ErrorData{}
	}
	e.Data.EndReason = &reason
	return e
}

// Send sends error to writer.
func (e *Error) Send(ctx context.Context, w http.ResponseWriter) error {
	loc := locale.Get(ctx)

	translated := Error{
		Type:    e.Type,
		Message: loc.GetC(REST_ERRORS_CONTEXT, e.Message),
		Details: slices.Clone(e.Details),
		Fields:  maps.Clone(e.Fields),
		Data:    e.Data,
	}

	ErrorsTotal.Inc(string(e.Type))
	w.Header().Set(headers.ContentType, "application/json; charset=utf-8")
	w.WriteHeader(e.Type.GetStatus())
	return json.NewEncoder(w).Encode(translated)
}

//nolint:dupl // Duplication is needed.
func handleMinValue(loc i18n.Locale, resterr *Error, fe validator.FieldError) {
	v, err := strconv.ParseInt(fe.Param(), 10, 32)
	if err != nil {
		return
	}
	value := int(v)

	var message string
	switch fe.Kind() {
	case reflect.String:
		message = loc.GetCN(
			"validation error",
			"value must have at least %d character",
			"value must have at least %d characters",
			value,
			value,
		)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		message = loc.GetC(
			"validation error",
			"value must be at least %d",
			value,
		)
	case reflect.Invalid,
		reflect.Bool,
		reflect.Uintptr,
		reflect.Complex64,
		reflect.Complex128,
		reflect.Array,
		reflect.Chan,
		reflect.Func,
		reflect.Interface,
		reflect.Map,
		reflect.Pointer,
		reflect.Slice,
		reflect.Struct,
		reflect.UnsafePointer:
		return
	}
	resterr.FieldError(fe.Field(), message)
}

//nolint:dupl // Duplication is needed.
func handleMaxValue(loc i18n.Locale, resterr *Error, fe validator.FieldError) {
	v, err := strconv.ParseInt(fe.Param(), 10, 32)
	if err != nil {
		return
	}
	value := int(v)

	var message string
	switch fe.Kind() {
	case reflect.String:
		message = loc.GetCN(
			"validation error",
			"value must have at most %d character",
			"value must have at most %d characters",
			value,
			value,
		)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		message = loc.GetC(
			"validation error",
			"value must be at most %d",
			value,
		)
	case reflect.Invalid,
		reflect.Bool,
		reflect.Uintptr,
		reflect.Complex64,
		reflect.Complex128,
		reflect.Array,
		reflect.Chan,
		reflect.Func,
		reflect.Interface,
		reflect.Map,
		reflect.Pointer,
		reflect.Slice,
		reflect.Struct,
		reflect.UnsafePointer:
		return
	}
	resterr.FieldError(fe.Field(), message)
}
