package mfa

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostWebAuthnOptions starts adding a security key or passkey: the
// browser passes the options to navigator.credentials.create.
func (r *Resources) HandlePostWebAuthnOptions(
	ctx context.Context,
	in PostWebAuthnOptionsInput,
) (route.Response, error) {
	if err := requireRecentAuth(&in.Session); err != nil {
		return route.Response{}, err
	}
	enr, err := r.mfa.StartWebAuthn(ctx, in.User.ID(), in.User.Email(), in.Session.Workspace)
	if err != nil {
		if restErr, ok := mfaError(err); ok {
			return route.Response{}, restErr
		}
		return route.Response{}, fmt.Errorf("failed to start the enrollment: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   WebAuthnOptionsOutput{Ceremony: enr.Ceremony, Options: enr.Options, Expires: enr.Expires},
	}, nil
}

// HandlePostWebAuthn adds the security key or passkey the browser created.
// The session then counts as having passed a second factor, which lifts
// its enrollment restriction.
func (r *Resources) HandlePostWebAuthn(ctx context.Context, in PostWebAuthnInput) (route.Response, error) {
	if err := requireRecentAuth(&in.Session); err != nil {
		return route.Response{}, err
	}
	factor, codes, err := r.mfa.ConfirmWebAuthn(ctx, in.User.ID(), in.Ceremony, in.Name, in.Credential)
	return r.factorAdded(ctx, &in.Session, factor, codes, err)
}

// RegisterPostWebAuthnOptionsRoute registers POST
// /users/me/mfa/webauthn/options.
func (r *Resources) RegisterPostWebAuthnOptionsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/me/mfa/webauthn/options",
		r.HandlePostWebAuthnOptions,
		route.WithAllowedInRestrictedSession(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&WebAuthnOptionsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The enrollment, to confirm within ten minutes"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The session's sign-in is not recent (RecentAuthRequired: POST /sessions/reauth first), or the instance turned security keys off (Forbidden)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Starts adding a security key")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Starts adding a security key or passkey: pass options to navigator.credentials.create, then send its result to POST /users/me/mfa/webauthn with the ceremony, from the same address. Needs a recent sign-in. Allowed in a session restricted to adding a second factor",
			),
		),
	)
}

// RegisterPostWebAuthnRoute registers POST /users/me/mfa/webauthn.
func (r *Resources) RegisterPostWebAuthnRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/me/mfa/webauthn",
		r.HandlePostWebAuthn,
		route.WithDecodeBody(),
		route.WithAllowedInRestrictedSession(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusCreated,
			&ConfirmOutput{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The security key is added; with the user's first factor, the recovery codes, shown once",
			),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewMfaInvalid(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The credential is invalid, or the key is already added"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The session's sign-in is not recent (RecentAuthRequired), or the instance turned security keys off (Forbidden)",
			),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown or expired enrollment"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Adds a security key")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Adds the security key or passkey navigator.credentials.create made for the options of POST /users/me/mfa/webauthn/options. The session then counts as having passed a second factor, which lifts a restriction to adding one. The user's first factor comes with recovery codes, shown once. Needs a recent sign-in",
			),
		),
	)
}
