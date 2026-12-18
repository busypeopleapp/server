package projectgroups

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet lists the project groups of the session workspace the caller
// sees: the open ones, and the private ones they are a member of (all of
// them for a workspace admin), by name.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	res, total, err := r.projects.ListGroups(
		ctx, in.WorkspaceID, actor(in.Workspace, in.User.ID()), in.Limit(), in.Offset(),
	)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list project groups: %w", err)
	}
	list := slicesteroid.Map(res, NewProjectGroupOutput)
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		GroupsOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers GET /project-groups.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&GroupsOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Project groups list"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project groups")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"List the project groups of the session workspace the caller sees, by name")),
		route.WithScope("tasks:read"),
	)
}
