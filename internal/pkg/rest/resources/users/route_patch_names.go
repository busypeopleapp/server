package users

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchNames handles the PATCH request to update a user's names in
// the instance.
func (r *Resources) HandlePatchNames(ctx context.Context, in PatchNamesInput) (route.Response, error) {
	return r.HandlePatchNamesByID(ctx, PatchNamesByIDInput{
		AuthenticatedInstanceAdmin: in.AuthenticatedInstanceAdmin,
		ID:                         in.ID,
		Title:                      in.Title,
		FirstName:                  in.FirstName,
		MiddleName:                 in.MiddleName,
		LastName:                   in.LastName,
		NickName:                   in.NickName,
	})
}

// RegisterPatchNamesRoute registers the PATCH /{id}/names route.
func (r *Resources) RegisterPatchNamesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{user_id}/names",
		r.HandlePatchNames,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&UserNamesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated user names"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User does not exist"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update user names in the instance")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Update the names a user has in the instance, outside any workspace. A null field means no change, an empty string removes the value.",
		)),
	)
}
