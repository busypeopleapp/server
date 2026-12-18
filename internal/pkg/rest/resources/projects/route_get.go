package projects

import (
	"context"
	"fmt"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet handles the GET request to list and search projects in the session workspace.
//
// Visibility: every workspace member sees public projects in their
// workspace; private projects are only listed when the caller is a
// member of them or a workspace admin. The filter is enforced
// in-SQL via `module.ListParams.Caller` and `.CallerIsWorkspaceAdmin`
// so paging totals stay accurate even with private rows hidden.
//
// `Caller` is read from the auth context rather than `in.User` so the
// helper degrades gracefully in test setups that don't wire the input
// struct's User — a missing caller hides every private project, which
// is the safe default.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	var (
		caller  types.IDV7
		wsAdmin bool
	)
	if uid := authctx.GetUserID(ctx); uid != nil {
		caller = *uid
		if in.Workspace != nil {
			var err error
			wsAdmin, err = in.Workspace.IsAdmin(ctx, caller)
			if err != nil {
				r.logger.Warn("failed to check workspace admin", zap.Error(err))
				return route.Response{}, resterrors.NewServer()
			}
		}
	}

	params := module.ListParams{
		Workspace:              in.WorkspaceID,
		Limit:                  in.Limit(),
		Offset:                 in.Offset(),
		Caller:                 caller,
		CallerIsWorkspaceAdmin: wsAdmin,
		Archived:               module.ArchivedFilter(in.Archived),
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	group, restErr := parseGroupFilter(ctx, in.Group)
	if restErr != nil {
		return route.Response{}, restErr
	}
	params.Group, params.WithoutGroup = group.id, group.none

	res, total, err := r.projects.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list projects: %w", err)
	}

	list, err := r.projectOutputs(ctx, in.Workspace, authctx.GetUserID(ctx), res)
	if err != nil {
		return route.Response{}, err
	}

	resp, restErr := route.MakePaginatedResponse(
		ctx,
		ProjectsOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET request to list and search projects.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&ProjectsOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Projects list"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets projects")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets a list of projects in the session workspace with an optional name filter",
			),
		),
		route.WithScope("tasks:read"),
	)
}
