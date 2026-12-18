package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID handles retrieving a user by its identifier.
func (r *Resources) HandleGetByID(ctx context.Context, in GetByIDInput) (route.Response, error) {
	usr, err := r.users.Get(ctx, in.ID)
	if errors.Is(err, usersPkg.ErrNoSuchUser) {
		return route.Response{}, resterrors.NewNotFound(
			locale.Get(ctx).Get("user does not exist"),
		)
	}
	if err != nil {
		return route.Response{}, err
	}

	if in.Details {
		res, detailsErr := r.getUserDetailsOutput(ctx, usr)
		if detailsErr != nil {
			return route.Response{}, detailsErr
		}
		if res.MFAEnabled, err = r.mfa.HasFactor(ctx, usr.ID()); err != nil {
			return route.Response{}, fmt.Errorf("failed to check the user's second factors: %w", err)
		}
		return route.Response{
			StatusCode: http.StatusOK,
			Response:   res,
		}, nil
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getUserOutput(usr),
	}, nil
}

// RegisterGetByIDRoute registers the GET /{id} route on the REST server.
func (r *Resources) RegisterGetByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{user_id}",
		r.HandleGetByID,
		route.WithResponse(
			http.StatusOK,
			&UserOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User information"),
		),
		route.WithResponse(
			http.StatusOK,
			&UserDetailsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User information with details"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get user by id")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Get user information by providing its identifier"),
		),
	)
}
