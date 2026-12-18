package exports

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	module "busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// downloadTimeout caps a download, streaming included.
const downloadTimeout = 30 * time.Minute

// HandleCreate starts an export of the caller's data in the session
// workspace.
func (r *Resources) HandleCreate(ctx context.Context, in CreateInput) (route.Response, error) {
	return r.request(ctx, module.RequestParams{
		Workspace: in.WorkspaceID, User: in.Session.User, RequestedBy: in.Session.User,
	})
}

// HandleAdminCreate starts an export of a member's data in a workspace,
// for an instance admin.
func (r *Resources) HandleAdminCreate(ctx context.Context, in AdminCreateInput) (route.Response, error) {
	return r.request(ctx, module.RequestParams{
		Workspace: in.WorkspaceID, User: in.UserID, RequestedBy: in.AuthenticatedInstanceAdmin.Session.User,
	})
}

// HandleList lists the caller's exports.
func (r *Resources) HandleList(ctx context.Context, in ListInput) (route.Response, error) {
	list, err := r.exports.List(ctx, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list exports: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK, Response: ListOutput{List: slicesteroid.Map(list, getExportOutput)},
	}, nil
}

// HandleContent streams one of the caller's archives.
func (r *Resources) HandleContent(ctx context.Context, in ContentInput) (route.Response, error) {
	e, body, err := r.exports.Open(ctx, in.ExportID, in.Session.User)
	switch {
	case errors.Is(err, module.ErrNoSuchExport):
		return route.Response{}, resterrors.NewNotFound()
	case errors.Is(err, module.ErrUnavailable):
		return route.Response{}, resterrors.NewNoStorage()
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to open an export: %w", err)
	}
	headers := http.Header{}
	headers.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(e.FileName()))
	headers.Set("X-Content-Type-Options", "nosniff")
	resp := route.Response{StatusCode: http.StatusOK, Body: body, ContentType: "application/zip", Headers: headers}
	if e.SizeBytes != nil {
		resp.ContentLength = *e.SizeBytes
	}
	return resp, nil
}

// RegisterRoutes registers the exports routes.
func (r *Resources) RegisterRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	created := route.WithResponse(http.StatusCreated, &ExportOutput{},
		loc.GetD(route.SPECS_DOC_DOMAIN, "Export started: the archive is built within minutes"))
	pending := route.WithResponse(http.StatusOK, &ExportOutput{},
		loc.GetD(route.SPECS_DOC_DOMAIN, "The same export, still being built"))
	limited := route.WithResponse(http.StatusTooManyRequests, &resterrors.Error{},
		loc.GetD(route.SPECS_DOC_DOMAIN, "This data was exported less than an hour ago (RateLimit)"))
	rest.AddRoute(s, ResourceID, http.MethodPost, "", r.HandleCreate,
		route.WithAllowedInLocked(), created, pending, limited,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Export my data from the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Starts an export of the caller's data in the workspace (GDPR access and portability): a ZIP archive with JSON files (profile, groups, projects, messages, comments, tasks, calendar, activity, notifications, settings), their pages as HTML and their files. A background job builds it, then a mail and a notification tell the caller, who downloads it until it expires, 7 days later. While their export is being built, returns it again. One export an hour. Allowed in read-only and locked workspaces.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/admin/{id}/members/{user_id}", r.HandleAdminCreate,
		created, pending, limited,
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such workspace, or the user is not one of its members")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Export a member's data (instance admin)")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Instance admin: starts an export of a member's data in a workspace, as the member could themself, on their written request. The archive is the admin's to download. Written to the admin log.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "", r.HandleList,
		route.WithResponse(http.StatusOK, &ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's exports")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my exports")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the exports the caller asked for, in every workspace, not expired yet, latest first (100 at most). Needs no workspace: it works after leaving one.",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{export_id}/content",
		r.HandleContent,
		route.WithRouteTimeout(downloadTimeout),
		route.WithResponse(
			http.StatusOK,
			&route.BinaryResponse{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The archive, a ZIP file"),
		),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such export of the caller's, not ready, or expired")),
		route.WithResponse(http.StatusServiceUnavailable, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The archive's storage is unavailable (NoStorage)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Download an export")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Streams the archive of one of the caller's exports, as busypeople-<workspace slug>-<date>.zip. Needs no workspace.",
		)),
	)
}

// request starts an export, mapping its errors: 201 when started, 200
// with the pending one.
func (r *Resources) request(ctx context.Context, params module.RequestParams) (route.Response, error) {
	e, created, err := r.exports.Request(ctx, params)
	switch {
	case errors.Is(err, module.ErrRateLimited):
		return route.Response{}, resterrors.NewRateLimit()
	case errors.Is(err, module.ErrNotMember), errors.Is(err, workspaces.ErrNoSuchWorkspace):
		return route.Response{}, resterrors.NewNotFound()
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to request an export: %w", err)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return route.Response{StatusCode: status, Response: getExportOutput(e)}, nil
}
