package mfa

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet lists the caller's second factors, how many recovery codes
// they have left and the browsers they trust.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	user := in.User.ID()
	enabled, err := r.mfa.Enabled(ctx)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the settings: %w", err)
	}
	kinds, err := r.mfa.EnabledKinds(ctx)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the settings: %w", err)
	}
	factors, err := r.mfa.Factors(ctx, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the factors: %w", err)
	}
	left, err := r.mfa.RecoveryCodesLeft(ctx, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to count the recovery codes: %w", err)
	}
	browsers, err := r.mfa.TrustedBrowsers(ctx, user)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the trusted browsers: %w", err)
	}
	out := GetOutput{
		Enabled:           enabled,
		Kinds:             kinds,
		Factors:           make([]FactorOutput, 0, len(factors)),
		RecoveryCodesLeft: left,
		TrustedBrowsers:   make([]TrustedBrowserOutput, 0, len(browsers)),
	}
	for _, f := range factors {
		out.Factors = append(out.Factors, getFactorOutput(f))
	}
	for _, b := range browsers {
		out.TrustedBrowsers = append(out.TrustedBrowsers, getTrustedBrowserOutput(b))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetRoute registers GET /users/me/mfa.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/me/mfa",
		r.HandleGet,
		route.WithAllowedInRestrictedSession(),
		route.WithResponse(
			http.StatusOK,
			&GetOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user's second factors"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists the user's second factors")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Lists the second factors of the user, how many recovery codes they have left and the browsers they trust to skip the second factor. Allowed in a session restricted to adding a second factor",
			),
		),
	)
}
