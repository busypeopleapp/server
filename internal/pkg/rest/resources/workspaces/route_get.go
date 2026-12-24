package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet handles the GET request to list and search workspaces.
func (r *Resources) HandleGet(ctx context.Context, in GetInput) (route.Response, error) {
	params := wsPkg.ListParams{
		Limit:  in.Limit(),
		Offset: in.Offset(),
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	if in.Slug != "" {
		params.Slug = &in.Slug
	}
	params.Deleted = in.Deleted

	wss, total, err := r.ws.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to search workspaces: %w", err)
	}

	list := slicesteroid.Map(wss, func(ws wsPkg.Workspace) WorkspaceOutput {
		return r.getAdminWorkspaceOutput(ctx, ws)
	})

	resp, restErr := route.MakePaginatedResponse(
		ctx,
		WorkspacesOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET request to list and search workspaces.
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
			&WorkspacesOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Workspaces list"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets workspaces")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets a list of workspaces with optional filters, deleted ones included unless deleted says otherwise: workspaces in use come first, then deleted ones, each by slug.",
			),
		),
	)
}
