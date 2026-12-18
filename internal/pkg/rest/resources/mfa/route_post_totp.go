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

// HandlePostTOTP starts adding an authenticator app: the user scans the
// returned URI, then confirms with a code.
func (r *Resources) HandlePostTOTP(ctx context.Context, in PostTOTPInput) (route.Response, error) {
	if err := requireRecentAuth(&in.Session); err != nil {
		return route.Response{}, err
	}
	enr, err := r.mfa.StartTOTP(ctx, in.User.ID(), in.User.Email())
	if err != nil {
		if restErr, ok := mfaError(err); ok {
			return route.Response{}, restErr
		}
		return route.Response{}, fmt.Errorf("failed to start the enrollment: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   EnrollmentOutput{Ceremony: enr.Ceremony, URI: enr.URI, Secret: enr.Secret, Expires: enr.Expires},
	}, nil
}

// HandlePostTOTPConfirm adds the authenticator app once a code it shows
// matches. The session then counts as having passed a second factor,
// which lifts its enrollment restriction.
func (r *Resources) HandlePostTOTPConfirm(ctx context.Context, in PostTOTPConfirmInput) (route.Response, error) {
	if err := requireRecentAuth(&in.Session); err != nil {
		return route.Response{}, err
	}
	factor, codes, err := r.mfa.ConfirmTOTP(ctx, in.User.ID(), in.Ceremony, in.Code, in.Name)
	return r.factorAdded(ctx, &in.Session, factor, codes, err)
}

// RegisterPostTOTPRoute registers POST /users/me/mfa/totp.
func (r *Resources) RegisterPostTOTPRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/me/mfa/totp",
		r.HandlePostTOTP,
		route.WithAllowedInRestrictedSession(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusOK,
			&EnrollmentOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The enrollment, to confirm within ten minutes"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The session's sign-in is not recent (RecentAuthRequired: POST /sessions/reauth first), or the instance turned authenticator apps off (Forbidden)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Starts adding an authenticator app")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Starts adding an authenticator app: show the URI as a QR code (or the secret to type), then confirm with POST /users/me/mfa/totp/confirm. Needs a recent sign-in. Allowed in a session restricted to adding a second factor",
			),
		),
	)
}

// RegisterPostTOTPConfirmRoute registers POST /users/me/mfa/totp/confirm.
func (r *Resources) RegisterPostTOTPConfirmRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/me/mfa/totp/confirm",
		r.HandlePostTOTPConfirm,
		route.WithDecodeBody(),
		route.WithAllowedInRestrictedSession(),
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(
			http.StatusCreated,
			&ConfirmOutput{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The authenticator app is added; with the user's first factor, the recovery codes, shown once",
			),
		),
		route.WithResponse(
			http.StatusUnauthorized,
			resterrors.NewMfaInvalid(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The code does not match"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The session's sign-in is not recent (RecentAuthRequired), or the instance turned authenticator apps off (Forbidden)",
			),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown or expired enrollment"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Confirms an authenticator app")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Adds the authenticator app once a code it shows matches. The session then counts as having passed a second factor, which lifts a restriction to adding one. The user's first factor comes with recovery codes, shown once. Needs a recent sign-in",
			),
		),
	)
}
