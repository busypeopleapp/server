package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleArchive archives a project, which makes it read-only. Project
// admins and workspace admins only.
func (r *Resources) HandleArchive(ctx context.Context, in ArchiveInput) (route.Response, error) {
	return r.setArchived(ctx, in, true)
}

// HandleUnarchive unarchives a project, which makes it editable again.
// Project admins and workspace admins only.
func (r *Resources) HandleUnarchive(ctx context.Context, in ArchiveInput) (route.Response, error) {
	return r.setArchived(ctx, in, false)
}

// RegisterArchiveRoutes registers POST /{id}/archive and /{id}/unarchive.
func (r *Resources) RegisterArchiveRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/{id}/archive",
		r.HandleArchive,
		route.WithResponse(http.StatusOK, &ProjectOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Archived project")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a project admin or a workspace admin")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Archive project")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Archive a project: it becomes read-only (its tasks, statuses, boards, milestones, sprints, labels, members, settings and the documents of its folder), until it is unarchived. It can still be read and deleted. Archiving an archived project keeps its archiving date.",
		)),
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/{id}/unarchive",
		r.HandleUnarchive,
		route.WithResponse(http.StatusOK, &ProjectOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Unarchived project")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a project admin or a workspace admin")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unarchive project")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Unarchive a project, which can be changed again.")),
	)
}

// setArchived is the shared body of archiving and unarchiving.
func (r *Resources) setArchived(ctx context.Context, in ArchiveInput, archived bool) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	user := in.User.ID()
	if restErr = r.requireProjectAdminAccess(ctx, in.Workspace, p, user); restErr != nil {
		return route.Response{}, restErr
	}

	p, err := r.projects.SetArchived(ctx, in.ID, archived, &user)
	if errors.Is(err, module.ErrNoSuchProject) {
		return route.Response{}, resterrors.NewNotFound(locale.Get(ctx).Get("project does not exist"))
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to archive project: %w", err)
	}
	return r.projectOutput(ctx, in.Workspace, authctx.GetUserID(ctx), p, http.StatusOK)
}
