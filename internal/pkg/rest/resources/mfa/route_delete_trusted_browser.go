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

// HandleDeleteTrustedBrowser stops trusting a browser of the caller: its
// next sign-in asks for the second factor again. Forgetting a browser
// makes signing in harder, not easier: no recent sign-in is needed.
func (r *Resources) HandleDeleteTrustedBrowser(ctx context.Context, in DeleteTrustedBrowserInput) (http.Header, error) {
	if err := r.mfa.DeleteTrustedBrowser(ctx, in.User.ID(), in.ID); err != nil {
		if restErr, ok := mfaError(err); ok {
			return nil, restErr
		}
		return nil, fmt.Errorf("failed to forget the browser: %w", err)
	}
	return nil, nil
}

// RegisterDeleteTrustedBrowserRoute registers DELETE
// /users/me/trusted-browsers/{browser_id}.
func (r *Resources) RegisterDeleteTrustedBrowserRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/me/trusted-browsers/{browser_id}",
		r.HandleDeleteTrustedBrowser,
		route.WithResponse(
			http.StatusNoContent,
			nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "The browser is no longer trusted"),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The user trusts no such browser"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Stops trusting a browser")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Stops trusting a browser of the user: its next sign-in asks for the second factor again",
			),
		),
	)
}
