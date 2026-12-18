package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetGrants lists the caller's grants on the session workspace,
// newest first.
func (r *Resources) HandleGetGrants(ctx context.Context, in GrantsInput) (route.Response, error) {
	grants, err := r.oauth.Grants(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list grants: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response: GrantsListOutput{List: slicesteroid.Map(grants, func(g module.GrantInfo) GrantOutput {
			return getGrantOutput(g, r.publicURL)
		})},
	}, nil
}

// HandleDeleteGrant revokes a grant of the caller on the session
// workspace.
func (r *Resources) HandleDeleteGrant(ctx context.Context, in GrantInput) (http.Header, error) {
	if err := r.oauth.RevokeGrant(ctx, in.WorkspaceID, in.Session.User, in.ID); err != nil {
		return nil, grantError(ctx, err)
	}
	return nil, nil
}

// HandleGetCalls lists the calls made with a grant of the caller, newest
// first.
func (r *Resources) HandleGetCalls(ctx context.Context, in CallsInput) (route.Response, error) {
	calls, total, err := r.oauth.Calls(ctx, in.WorkspaceID, in.Session.User, in.ID, in.Limit(), in.Offset())
	if err != nil {
		return route.Response{}, grantError(ctx, err)
	}
	out := slicesteroid.Map(calls, getCallOutput)
	resp, restErr := route.MakePaginatedResponse(ctx, CallsListOutput{List: out}, int64(len(out)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGrantRoutes registers the grant routes.
func (r *Resources) RegisterGrantRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/grants/{id}/calls", r.HandleGetCalls,
		route.WithPagination(),
		route.WithPaginatedResponse(&CallsListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Tool calls, newest first")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such grant for the caller in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List an app's calls")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The calls (such as MCP tool calls) made with one of the caller's grants, newest first.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/grants/{id}", r.HandleDeleteGrant,
		route.WithAllowedInReadOnly(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Grant revoked")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such grant for the caller in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Disconnect an app")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes one of the caller's grants on the session workspace. The client loses access at once.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/grants", r.HandleGetGrants,
		route.WithResponse(http.StatusOK, &GrantsListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's grants")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the caller's connected apps")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The caller's grants on the session workspace (one per approved app and resource), newest first.",
		)),
	)
}

// grantError maps the errors of a grant.
func grantError(ctx context.Context, err error) error {
	if errors.Is(err, module.ErrNoSuchGrant) {
		return resterrors.NewNotFound(locale.Get(ctx).Get("no such grant for the caller in this workspace"))
	}
	return fmt.Errorf("failed to handle a grant: %w", err)
}
