package projectgroups

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost creates a project group in the session workspace, with the
// caller as its first admin. Only workspace admins may create one.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	g, err := r.projects.CreateGroup(ctx, module.CreateGroupParams{
		Workspace:   in.WorkspaceID,
		Name:        in.Name,
		Description: in.Description,
		LucideIcon:  in.LucideIcon,
		Private:     in.Private,
		Creator:     in.User.ID(),
	})
	if err != nil {
		return route.Response{}, r.groupError(ctx, err)
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   NewProjectGroupOutput(g),
	}, nil
}

// RegisterPostRoute registers POST /project-groups.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &ProjectGroupOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created project group")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A project group with this name already exists in the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create project group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Create a project group in the session workspace; its creator becomes its first admin")),
	)
}
