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
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchNamesByID handles the PATCH request to update user names.
func (r *Resources) HandlePatchNamesByID(ctx context.Context, in PatchNamesByIDInput) (route.Response, error) {
	loc := locale.Get(ctx)

	usr, err := r.users.Get(ctx, in.ID)
	if errors.Is(err, usersPkg.ErrNoSuchUser) {
		return route.Response{}, resterrors.NewNotFound(loc.Get("user does not exist"))
	}
	if err != nil {
		return route.Response{}, err
	}

	if in.Workspace.Valid {
		member, errMember := r.workspaces.IsMember(ctx, in.Workspace.IDV7, in.ID)
		if errMember != nil {
			return route.Response{}, fmt.Errorf("failed to check workspace membership: %w", errMember)
		}
		if !member {
			return route.Response{}, resterrors.NewNotFound(loc.Get("user is not a member of this workspace"))
		}
		var nameErr *wsPkg.MemberNameError
		if errNames := r.workspaces.CheckNamesUsed(ctx, in.Workspace.IDV7, wsPkg.MemberNames{
			Title: in.Title, NickName: in.NickName,
		}); errors.As(errNames, &nameErr) {
			restErr := resterrors.NewInvalidRequest(loc.Get("invalid member names"))
			restErr.FieldError(nameErr.Field, loc.Get("not used in this workspace"))
			return route.Response{}, restErr
		} else if errNames != nil {
			return route.Response{}, errNames
		}
	}

	names, err := usr.SetNames(ctx, in.Workspace, usersPkg.Names{
		Title:      in.Title,
		FirstName:  in.FirstName,
		MiddleName: in.MiddleName,
		LastName:   in.LastName,
		NickName:   in.NickName,
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to update user names: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   getUserNamesOutput(names),
	}, nil
}

// RegisterPatchNamesByIDRoute registers the PATCH /{id}/names/{workspace} route.
func (r *Resources) RegisterPatchNamesByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{user_id}/names/{workspace:.*}",
		r.HandlePatchNamesByID,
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
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update user names")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Update user names for a workspace. An empty workspace means instance-level names: prefer PATCH /users/{user_id}/names for them. A null field means no change, an empty string removes the value.",
			),
		),
	)
}
