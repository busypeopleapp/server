package users

import (
	"context"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchByID handles the PATCH request to update a user.
func (r *Resources) HandlePatchByID(ctx context.Context, in PatchByIDInput) (route.Response, error) {
	usr, err := r.users.Update(ctx, r.auth, in.ID, usersPkg.UpdateParams{
		Password:      in.Password,
		InstanceAdmin: in.InstanceAdmin,
		Active:        in.Active,
		Locale:        in.Locale,
		TimeZone:      in.TimeZone,
		Admin:         authctx.GetUserID(ctx),
	})

	if errors.Is(err, usersPkg.ErrInvalidTimeZone) {
		return route.Response{}, timeZoneError(ctx)
	}
	if errors.Is(err, usersPkg.ErrInvalidLocale) {
		return route.Response{}, localeError(ctx)
	}
	if errors.Is(err, usersPkg.ErrNoSuchUser) {
		return route.Response{}, resterrors.NewNotFound(
			locale.Get(ctx).Get("user does not exist"),
		)
	}
	if err != nil {
		return route.Response{}, passwordError(locale.Get(ctx), err)
	}
	if in.Active != nil && !*in.Active {
		r.endDeactivatedSessions(ctx, in.ID)
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getUserOutput(usr),
	}, nil
}

// RegisterPatchByIDRoute registers the PATCH /{id} route on the REST server.
func (r *Resources) RegisterPatchByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{user_id}",
		r.HandlePatchByID,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&UserOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated user information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User does not exist"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid password (field error on password)"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a user")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Update user properties by providing its identifier, by an instance admin. Deactivating a user ends their sessions (account_deactivated). Users change their own time zone with PATCH /users/me.",
		)),
	)
}

// timeZoneError is the field error of an unknown time zone.
func timeZoneError(ctx context.Context) error {
	e := resterrors.NewInvalidRequest()
	e.FieldError("time_zone", locale.Get(ctx).Get("give a known IANA time zone, or null"))
	return e
}

// localeError is the field error of an unsupported locale.
func localeError(ctx context.Context) error {
	e := resterrors.NewInvalidRequest()
	e.FieldError("locale", locale.Get(ctx).Get("give a supported locale, like en_US or fr_FR"))
	return e
}

// endDeactivatedSessions ends every session of a deactivated user
// (account_deactivated), once the deactivation is committed. A failure is
// only logged: the auth middleware refuses an inactive user's sessions.
func (r *Resources) endDeactivatedSessions(ctx context.Context, user types.IDV7) {
	if _, err := r.auth.EndOtherSessions(ctx, user, types.NullIDV7{}, auth.EndReasonAccountDeactivated); err != nil {
		r.logger.Warn("failed to end the sessions of a deactivated user", zap.Error(err))
	}
}
