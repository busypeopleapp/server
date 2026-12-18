package projects

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMy handles the GET request to list the projects the authenticated
// user is a member of within the session workspace: their favorites first,
// then the most recently active.
func (r *Resources) HandleGetMy(ctx context.Context, in GetMyInput) (route.Response, error) {
	group, restErr := parseGroupFilter(ctx, in.Group)
	if restErr != nil {
		return route.Response{}, restErr
	}
	res, err := r.projects.MyProjects(ctx, in.User.ID(), in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list user projects: %w", err)
	}

	res = slices.DeleteFunc(res, func(p module.MyProject) bool { return !group.keeps(p) })
	outputs, err := r.projectOutputs(
		ctx,
		in.Workspace,
		new(in.User.ID()),
		slicesteroid.Map(res, func(p module.MyProject) module.Project { return p.Project }),
	)
	if err != nil {
		return route.Response{}, err
	}
	list := make([]MyProjectOutput, len(res))
	for n, p := range res {
		list[n] = MyProjectOutput{ProjectOutput: outputs[n], Favorite: p.Favorite, ActiveAt: p.ActiveAt}
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   MyProjectsOutput{List: list},
	}, nil
}

// RegisterGetMyRoute registers the GET /my route.
func (r *Resources) RegisterGetMyRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/my",
		r.HandleGetMy,
		route.WithResponse(
			http.StatusOK,
			&MyProjectsOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Projects the user is a member of"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets my projects")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Gets the list of projects in the session workspace the authenticated user is a member of: their favorites first, then the most recently active",
			),
		),
		route.WithScope("tasks:read"),
	)
}
