package workspaces

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/workspaces"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatch lets workspace admins change the name and description of
// their workspace. The slug, part of its URL, stays for instance admins
// (`PATCH /workspaces/{id}`): changing it breaks every link to the
// workspace.
func (r *Resources) HandlePatch(ctx context.Context, in PatchInput) (route.Response, error) {
	loc := locale.Get(ctx)
	params := module.UpdateParams{Admin: &in.Session.User}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			restErr := resterrors.NewInvalidRequest(loc.Get("the workspace name cannot be blank"))
			restErr.FieldError("name", loc.Get("required"))
			return route.Response{}, restErr
		}
		params.Name = &name
	}
	if in.Description != nil {
		params.Description = new(strings.TrimSpace(*in.Description))
	}
	if params.Name == nil && params.Description == nil {
		return r.getWSResponse(ctx, in.Workspace, nil)
	}

	ws, err := r.ws.Update(ctx, in.WorkspaceID, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to update workspace: %w", err)
	}
	return r.getWSResponse(ctx, ws, nil)
}

// RegisterPatchRoute registers PATCH /workspaces.
func (r *Resources) RegisterPatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPatch, "",
		r.HandlePatch,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &WorkspaceOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated workspace information")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Blank or too long name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update the session workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Workspace admins change the name and description of their workspace: a field left out is unchanged, an empty description clears it. The name cannot be blank. The slug, part of the workspace's URL, is changed by instance admins only.",
		)),
	)
}
