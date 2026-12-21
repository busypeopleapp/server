package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Errors the server answers, as [*APIError] matching them with
// [errors.Is].
var (
	// ErrUnauthorized is a 401: no session, or the session ended (signed
	// out, expired, revoked). Sign in again.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrForbidden is a 403: the user may not do this.
	ErrForbidden = errors.New("forbidden")
	// ErrNotFound is a 404: no such thing, or not one the user can see.
	ErrNotFound = errors.New("not found")
	// ErrConflict is a 409: the request conflicts with the current state,
	// such as a slug taken.
	ErrConflict = errors.New("conflict")
	// ErrInvalid is a 422: an invalid field, see [APIError.Fields].
	ErrInvalid = errors.New("invalid request")
	// ErrAppUpdateRequired is a 426 (AppUpdateRequired): the app, as
	// [WithClientName] names it, is older than the instance's minimum
	// version of it. Tell the user to update it; [APIError.AppUpdate]
	// gives the minimum. Its session can still sign out.
	ErrAppUpdateRequired = errors.New("app update required")
	// ErrIncompatibleVersion is a [*VersionError]: the server does not
	// speak the client's API.
	ErrIncompatibleVersion = errors.New("incompatible server version")
)

// APIError is an answer of the server outside 2xx.
//
//nolint:revive // Named like the other SDKs' (saasclient.APIError); the models already have Error* types.
type APIError struct {
	// Status is the HTTP status.
	Status int `json:"-"`
	// Type is the error's code: Unauthorized, NotFound, InvalidRequest...;
	// the HTTP status's text when the answer has none.
	Type string `json:"type"`
	// Message is the server's message, translated in the request's
	// language.
	Message string `json:"message"`
	// Details are optional details.
	Details []string `json:"details,omitempty"`
	// Fields are the errors per field of an invalid request.
	Fields map[string][]string `json:"fields,omitempty"`
	// Data are the structured values of some errors (ErrorData in the
	// spec), as the server sent them.
	Data json.RawMessage `json:"data,omitempty"`
}

// Error describes the error.
func (e *APIError) Error() string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "busypeople api: %d %s", e.Status, e.Type)
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	for field, errs := range e.Fields {
		_, _ = fmt.Fprintf(&b, "; %s: %s", field, strings.Join(errs, ", "))
	}
	return b.String()
}

// Is matches the error with ErrUnauthorized, ErrForbidden, ErrNotFound,
// ErrConflict, ErrInvalid and ErrAppUpdateRequired.
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.Status == http.StatusUnauthorized
	case ErrForbidden:
		return e.Status == http.StatusForbidden
	case ErrNotFound:
		return e.Status == http.StatusNotFound
	case ErrConflict:
		return e.Status == http.StatusConflict
	case ErrInvalid:
		return e.Status == http.StatusUnprocessableEntity
	case ErrAppUpdateRequired:
		return e.Status == http.StatusUpgradeRequired
	default:
		return false
	}
}

// AppUpdate is what an [ErrAppUpdateRequired] error tells: the app the
// instance refused, and the oldest version of it the instance takes.
type AppUpdate struct {
	// Kind is the kind of app refused: desktop, android, iphone, ipad or
	// cli.
	Kind string `json:"app_kind"`
	// MinVersion is the oldest version of it the instance takes, as
	// major.minor.patch.
	MinVersion string `json:"min_version"`
}

// AppUpdate returns what an [ErrAppUpdateRequired] error tells; false for
// any other error.
func (e *APIError) AppUpdate() (AppUpdate, bool) {
	var out AppUpdate
	if !errors.Is(e, ErrAppUpdateRequired) || len(e.Data) == 0 || json.Unmarshal(e.Data, &out) != nil {
		return AppUpdate{}, false
	}
	return out, true
}

// VersionError is the error of [New] when the server does not speak the
// client's API: another major version, or an older minor one, which may
// lack routes the client knows.
type VersionError struct {
	// Client is the client's version, [Version].
	Client string
	// Server is the server's version.
	Server string
}

// Error describes the error.
func (e *VersionError) Error() string {
	return fmt.Sprintf(
		"busypeople api: the server's version %s is not compatible with the client's %s",
		e.Server,
		e.Client,
	)
}

// Is matches the error with ErrIncompatibleVersion.
func (e *VersionError) Is(target error) bool {
	return target == ErrIncompatibleVersion
}

// maxErrorBody is the most of an error answer read.
const maxErrorBody = 1 << 20

// newAPIError reads the error answer res, and closes its body.
func newAPIError(res *http.Response) *APIError {
	defer func() { _ = res.Body.Close() }()
	apiErr := &APIError{Status: res.StatusCode}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
	if err != nil || json.Unmarshal(data, apiErr) != nil || apiErr.Type == "" {
		apiErr.Type = http.StatusText(res.StatusCode)
	}
	apiErr.Status = res.StatusCode
	return apiErr
}
