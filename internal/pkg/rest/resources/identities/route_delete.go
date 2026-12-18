package identities

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/signin"
)

//go:generate bptool inputs -in $GOFILE

// HandleDelete unlinks an identity of the caller, never their last way to
// sign in.
func (r *Resources) HandleDelete(ctx context.Context, in DeleteInput) (route.Response, error) {
	err := r.signin.Unlink(ctx, in.User, in.ID)
	switch {
	case errors.Is(err, signin.ErrNoSuchIdentity):
		return route.Response{}, resterrors.NewNotFound()
	case errors.Is(err, signin.ErrLastMethod):
		return route.Response{}, resterrors.NewLastSignInMethod()
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to unlink the identity: %w", err)
	}
	return route.Response{StatusCode: http.StatusNoContent}, nil
}

// RegisterDeleteRoute registers DELETE /users/me/identities/{identity_id}.
func (r *Resources) RegisterDeleteRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/me/identities/{identity_id}",
		r.HandleDelete,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "The identity is unlinked")),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewLastSignInMethod(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "It is the account's last way to sign in: choose a password first"),
		),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such identity"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unlinks an identity")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Unlinks an identity from the user's account: the provider no longer signs them in. The account's last way to sign in (no password, no other identity) cannot be unlinked",
			),
		),
	)
}
