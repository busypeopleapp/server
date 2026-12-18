package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost handles the POST request to create a new user.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	usr, err := r.users.Create(ctx, usersPkg.CreateParams{
		Email:  in.Email,
		Locale: in.Locale,
		Admin:  authctx.GetUserID(ctx),
	})
	if err != nil {
		if errors.Is(err, usersPkg.ErrEmailAlreadyExists) {
			return route.Response{}, resterrors.NewConflict(
				locale.Get(ctx).Get("another user by this email already exists"),
			)
		}
		return route.Response{}, fmt.Errorf("failed to create user: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   getUserOutput(usr),
	}, nil
}

// RegisterPostRoute registers the POST route for creating a user.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&UserOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created user information"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A user with this email already exists"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Creates a user")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Creates a new user"),
		),
	)
}
