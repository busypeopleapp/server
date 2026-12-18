package projects

import (
	"context"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchID handles updating a project. Authorization: project admin or
// workspace admin.
func (r *Resources) HandlePatchID(ctx context.Context, in PatchIDInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}

	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}

	params := module.UpdateParams{
		Admin: authctx.GetUserID(ctx),
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	// Description / LucideIcon are pointers in the input, so omitted
	// (nil) means "leave alone" while an explicit empty string means
	// "clear" (stored as "" in the column).
	if in.Description != nil {
		params.Description = in.Description
	}
	if in.LucideIcon != nil {
		params.LucideIcon = in.LucideIcon
	}
	if in.Private != nil {
		params.Private = in.Private
	}
	params.Slug = in.Slug
	params.MilestonesEnabled = in.MilestonesEnabled
	sprints, restErr := sprintSettingsParams(
		ctx,
		in.SprintsEnabled,
		in.SprintStartDay,
		in.SprintLengthDays,
		in.SprintBeginDate,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	params.Sprints = sprints

	p, err := r.projects.Update(ctx, p.ID(), params)
	if errors.Is(err, module.ErrUsedName) {
		conflict := resterrors.NewConflict()
		conflict.FieldError("name", loc.Get("a project with this name already exists in the workspace"))
		return route.Response{}, conflict
	}
	if errors.Is(err, module.ErrUsedSlug) {
		conflict := resterrors.NewConflict()
		conflict.FieldError("slug", loc.Get("a project with this slug already exists in the workspace"))
		return route.Response{}, conflict
	}
	if restErr = projectSprintSettingsError(ctx, err); restErr != nil {
		return route.Response{}, restErr
	}
	if errors.Is(err, module.ErrInvalidSlug) {
		invalid := resterrors.NewInvalidRequest()
		invalid.FieldError("slug", loc.Get("slug is not valid"))
		return route.Response{}, invalid
	}
	if err != nil {
		r.logger.Warn("failed to update project", zap.Error(err))
		return route.Response{}, resterrors.NewServer()
	}

	return r.projectOutput(ctx, in.Workspace, authctx.GetUserID(ctx), p, http.StatusOK)
}

// RegisterPatchIDRoute registers the PATCH /{id} route.
func (r *Resources) RegisterPatchIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{id}",
		r.HandlePatchID,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&ProjectOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated project information"),
		),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A project with this name already exists in the workspace"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a project admin nor a workspace admin"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update project")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Update some project properties"),
		),
	)
}
