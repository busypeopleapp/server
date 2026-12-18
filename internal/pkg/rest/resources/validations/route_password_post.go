package validations

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePasswordPost handles the POST request for password validation.
func (r *Resources) HandlePasswordPost(ctx context.Context, in PasswordPostInput) (route.Response, error) {
	loc := locale.Get(ctx)

	score, err := r.auth.PasswordScore(ctx, in.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrPasswordEmpty):
			return scoreOutputResponse(false, 0, loc.GetC("password error", "empty")), nil
		case errors.Is(err, auth.ErrPasswordTooCommon):
			return scoreOutputResponse(false, 0, loc.GetC("password error", "too common")), nil
		case errors.Is(err, auth.ErrPasswordTooShort):
			return scoreOutputResponse(false, 0, loc.GetC("password error", "too short")), nil
		case errors.Is(err, auth.ErrPasswordTooSimple):
			return scoreOutputResponse(false, 0, loc.GetC("password error", "too simple")), nil
		default:
			return route.Response{}, err
		}
	}

	return scoreOutputResponse(true, score), nil
}

// RegisterPasswordPostRoute registers the POST request for password validation.
func (r *Resources) RegisterPasswordPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/password",
		r.HandlePasswordPost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&ScoreOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Validation response"),
		),
		route.WithSummary("Validate a password"),
		route.WithDescription("Checks if password is valid and gives it a score"),
	)
}
