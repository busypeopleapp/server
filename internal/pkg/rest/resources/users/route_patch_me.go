package users

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchMe handles the PATCH request of the session user changing
// their own preferences.
func (r *Resources) HandlePatchMe(ctx context.Context, in PatchMeInput) (route.Response, error) {
	me := in.User.ID()
	usr, err := r.users.Update(ctx, r.auth, me, usersPkg.UpdateParams{
		TimeZone: in.TimeZone, Locale: in.Locale, Admin: &me,
	})
	if errors.Is(err, usersPkg.ErrInvalidTimeZone) {
		return route.Response{}, timeZoneError(ctx)
	}
	if errors.Is(err, usersPkg.ErrInvalidLocale) {
		return route.Response{}, localeError(ctx)
	}
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: getUserOutput(usr)}, nil
}

// RegisterPatchMeRoute registers the PATCH /me route on the REST server.
func (r *Resources) RegisterPatchMeRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/me", r.HandlePatchMe,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &UserOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Updated user information")),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown time zone or locale (field error on time_zone or locale)"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update my preferences")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes the session user's own preferences: their IANA time zone (null to use the device's), and their locale, the language of what the server writes for them (emails, .ics feeds and CalDAV). Fields left out are kept. Other tabs follow through the user.updated realtime frame, which carries both.",
		)),
	)
}
