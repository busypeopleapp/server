package integration

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Errors the SDK answers, wrapped or as [*APIError] and [*TokenError]
// matching them with [errors.Is].
var (
	// ErrInvalidClient tells the installation's credentials no longer
	// work: it was removed, or its secret rotated and it must run its
	// setup again. Retrying does not help.
	ErrInvalidClient = errors.New("the installation was removed or its secret changed")
	// ErrUnavailable tells integrations are off for the workspace (the
	// instance, plan or workspace switch): it works again once they are
	// on, nothing is lost meanwhile.
	ErrUnavailable = errors.New("integrations are off for the workspace")
	// ErrScope tells the token does not allow the call: the route needs a
	// scope the installation does not hold, or is closed to integrations.
	ErrScope = errors.New("the installation's scopes do not allow this call")
	// ErrRateLimited tells the installation made too many calls this
	// minute; [APIError.RetryAfter] says when to try again.
	ErrRateLimited = errors.New("too many calls")
	// ErrUnauthorized tells the server refused the access token, even
	// renewed.
	ErrUnauthorized = errors.New("the access token was refused")
	// ErrAddressRefused tells the check of [WithAddressCheck] refused an
	// address: nothing was sent to it. The error also matches the check's.
	ErrAddressRefused = errors.New("the address is refused")
	// ErrNotFound is a 404: nothing there, or nothing the bot can see.
	ErrNotFound = errors.New("not found")
	// ErrNoRealtime tells the server has no realtime WebSocket (no cache
	// store).
	ErrNoRealtime = errors.New("the server has no realtime WebSocket")
	// ErrRetry is for handlers to wrap: the webhook answers 503 instead
	// of 200, so the server delivers the event again later. Over the
	// WebSocket it is only reported: the socket moves on.
	ErrRetry = errors.New("handle the event again later")
	// ErrInvitationExpired tells the bot joins a call too late: it has 1
	// minute after its invitation.
	ErrInvitationExpired = errors.New("the invitation to the call expired")
	// ErrPageChanged tells someone saved another version of the page
	// since the one the content was written on: read it again.
	ErrPageChanged = errors.New("the page changed since")
	// ErrPageLiveEdited tells members edit the page, or another
	// integration writes it live: it cannot be written live now.
	ErrPageLiveEdited = errors.New("the page is being edited")
	// ErrFormAnswered tells an answer to a form comes too late: it was
	// answered already, submitted again, canceled or deleted since.
	ErrFormAnswered = errors.New("the form was answered already, or is over")
	// ErrInvalidSettingsCode tells a settings code cannot be exchanged
	// ([Client.ExchangeSettings]): it is unknown, expired, already used or of
	// another installation, or who opened the settings no longer is an admin.
	ErrInvalidSettingsCode = errors.New("the settings code is invalid, expired or already used")
	// ErrFileTooLarge tells a file is larger than the server takes.
	ErrFileTooLarge = errors.New("the file is too large")
	// ErrQuota tells a limit of the workspace's plan is reached: for a file,
	// its storage.
	ErrQuota = errors.New("a quota of the workspace is reached")
	// ErrFileType tells the server does not take files of this media type,
	// or that the content is not what its media type says.
	ErrFileType = errors.New("the media type of the file is refused")
	// ErrNoStorage tells the workspace has nowhere to store files.
	ErrNoStorage = errors.New("the workspace has no storage for files")
	// ErrInvalidFile tells a file cannot be used there; [APIError.InvalidFiles]
	// says which. In a message, it is not a file the bot uploaded for the
	// chat, its content was not uploaded, or another message has it. In a
	// description, a page or a comment, it does not exist, is a chat's, has no
	// content, or is not an image where one is needed.
	ErrInvalidFile = errors.New("a file cannot be used there")
	// ErrTooManyFiles tells a message has more files than the workspace
	// allows; [APIError.MaxFiles] says how many it does.
	ErrTooManyFiles = errors.New("too many files in the message")
	// ErrFilesNotChanged tells the server is too old to change the files of a
	// message: they stay as they were, but the rest of the edit was made.
	ErrFilesNotChanged = errors.New("the server is too old to change the files of a message")
	// ErrInvalidManifest tells a [Manifest] lacks a field the server
	// requires ([Manifest.Validate]).
	ErrInvalidManifest = errors.New("invalid manifest")
)

// The REST errors' types the SDK tells apart.
const (
	errorTypeBadAuthentication = "BadAuthentication"
	errorTypeIntegrationsOff   = "IntegrationsOff"
	errorTypeIntegrationScope  = "IntegrationScope"
	errorTypeRateLimit         = "RateLimit"
	errorTypeNoRealtime        = "NoRealtime"
	errorTypeInvitationExpired = "BotInvitationExpired"
	errorTypePageChanged       = "PageChanged"
	errorTypePageLiveEdited    = "PageLiveEdited"
	errorTypePayloadTooLarge   = "PayloadTooLarge"
	errorTypePlanQuota         = "PlanQuota"
	errorTypeMediaType         = "UnsupportedMediaType"
	errorTypeNoStorage         = "NoStorage"
)

// APIError is an error answer of the REST API.
type APIError struct {
	// Status is the HTTP status.
	Status int `json:"-"`
	// Type is the error's code: IntegrationScope, IntegrationsOff,
	// RateLimit, BadAuthentication, NotFound, InvalidRequest...
	Type string `json:"type"`
	// Message is the translated message.
	Message string `json:"message"`
	// Details are optional details: the missing scope of an
	// IntegrationScope, the switch off of an IntegrationsOff.
	Details []string `json:"details,omitempty"`
	// Fields are the errors per field of an invalid request.
	Fields map[string][]string `json:"fields,omitempty"`
	// Data is the values of some errors, in JSON: [APIError.InvalidFiles] and
	// [APIError.MaxFiles] read them.
	Data json.RawMessage `json:"data,omitempty"`
	// RetryAfter is when to try again, from the Retry-After header of a 429,
	// or of a 503: 0 without one.
	RetryAfter time.Duration `json:"-"`
}

// Error describes the error.
func (e *APIError) Error() string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "busypeople: %d %s", e.Status, e.Type)
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	if len(e.Details) > 0 {
		b.WriteString(" (")
		b.WriteString(strings.Join(e.Details, ", "))
		b.WriteString(")")
	}
	return b.String()
}

// Is matches the SDK's errors: [ErrScope], [ErrUnavailable],
// [ErrRateLimited], [ErrUnauthorized], [ErrNotFound], [ErrNoRealtime],
// [ErrInvitationExpired], [ErrPageChanged], [ErrPageLiveEdited],
// [ErrFileTooLarge], [ErrQuota], [ErrFileType], [ErrNoStorage],
// [ErrInvalidFile] and [ErrTooManyFiles].
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrScope:
		return e.Type == errorTypeIntegrationScope
	case ErrUnavailable:
		return e.Type == errorTypeIntegrationsOff
	case ErrRateLimited:
		return e.Type == errorTypeRateLimit || e.Status == 429
	case ErrUnauthorized:
		return e.Type == errorTypeBadAuthentication
	case ErrNotFound:
		return e.Status == 404
	case ErrNoRealtime:
		return e.Type == errorTypeNoRealtime
	case ErrInvitationExpired:
		return e.Type == errorTypeInvitationExpired
	case ErrPageChanged:
		return e.Type == errorTypePageChanged
	case ErrPageLiveEdited:
		return e.Type == errorTypePageLiveEdited
	case ErrFileTooLarge:
		return e.Type == errorTypePayloadTooLarge
	case ErrQuota:
		return e.Type == errorTypePlanQuota
	case ErrFileType:
		return e.Type == errorTypeMediaType
	case ErrNoStorage:
		return e.Type == errorTypeNoStorage
	case ErrInvalidFile:
		return len(e.InvalidFiles()) > 0
	case ErrTooManyFiles:
		return e.data().MaxFiles != nil
	}
	return false
}

// InvalidFiles are the ids of the files an [ErrInvalidFile] is about: all
// those refused in a message, the first one in a description, a page or a
// comment.
func (e *APIError) InvalidFiles() []string {
	return e.data().InvalidFiles
}

// MaxFiles is how many files a message has at most, for an
// [ErrTooManyFiles]; 0 for another error.
func (e *APIError) MaxFiles() int {
	if n := e.data().MaxFiles; n != nil {
		return *n
	}
	return 0
}

// MissingScope is the scope an IntegrationScope error names; empty for
// a route closed to integrations, or another error.
func (e *APIError) MissingScope() Scope {
	if e.Type != errorTypeIntegrationScope || len(e.Details) == 0 {
		return ""
	}
	return Scope(e.Details[0])
}

// errorData is what the SDK reads of the values of an error.
type errorData struct {
	InvalidFiles []string `json:"invalid_files"`
	MaxFiles     *int     `json:"max_files"`
}

// data reads the values of the error; none when it has no valid ones.
func (e *APIError) data() errorData {
	var d errorData
	if len(e.Data) == 0 || json.Unmarshal(e.Data, &d) != nil {
		return errorData{}
	}
	return d
}

// TokenError is an error answer of the OAuth token endpoint.
type TokenError struct {
	// Status is the HTTP status.
	Status int `json:"-"`
	// Code is the OAuth error: invalid_client (the credentials no longer
	// work), unauthorized_client (integrations are off), server_error...
	Code string `json:"error"`
	// Description tells more.
	Description string `json:"error_description,omitempty"`
	// RetryAfter is when to try again, from the Retry-After header: 0
	// without one.
	RetryAfter time.Duration `json:"-"`
}

// Error describes the error.
func (e *TokenError) Error() string {
	msg := fmt.Sprintf("busypeople: token endpoint answered %d %s", e.Status, e.Code)
	if e.Description != "" {
		msg += ": " + e.Description
	}
	return msg
}

// Is matches [ErrInvalidClient] (invalid_client) and [ErrUnavailable]
// (unauthorized_client).
func (e *TokenError) Is(target error) bool {
	switch target {
	case ErrInvalidClient:
		return e.Code == "invalid_client"
	case ErrUnavailable:
		return e.Code == "unauthorized_client"
	}
	return false
}
