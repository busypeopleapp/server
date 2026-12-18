package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetStartHere lists the pages pinned for newcomers that the caller
// can open, in pin order; with `all`, every pinned page, for workspace
// admins.
func (r *Resources) HandleGetStartHere(ctx context.Context, in StartHereInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	var pages []docsModule.StartHerePage
	switch {
	case in.All && !viewer.Admin:
		return route.Response{}, resterrors.NewForbidden(
			locale.Get(ctx).Get("only a workspace admin can list every pinned page"))
	case in.All:
		pages, err = r.documents.StartHereAll(ctx, in.WorkspaceID)
	default:
		pages, err = r.documents.StartHere(ctx, in.WorkspaceID, viewer)
	}
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out, err := r.startHereOutput(ctx, in.WorkspaceID, viewer, pages)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutStartHere pins a page for newcomers, last. Workspace admins only.
func (r *Resources) HandlePutStartHere(ctx context.Context, in DocumentInput) (http.Header, error) {
	if err := r.requireStartHereAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return nil, err
	}
	if err := r.documents.PinStartHere(ctx, in.WorkspaceID, in.DocumentID, in.Session.User); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandleDeleteStartHere unpins a page. Workspace admins only.
func (r *Resources) HandleDeleteStartHere(ctx context.Context, in DocumentInput) (http.Header, error) {
	if err := r.requireStartHereAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return nil, err
	}
	if err := r.documents.UnpinStartHere(ctx, in.WorkspaceID, in.DocumentID); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// HandlePutStartHereOrder orders the pinned pages. Workspace admins only.
func (r *Resources) HandlePutStartHereOrder(ctx context.Context, in StartHereOrderInput) (http.Header, error) {
	if err := r.requireStartHereAdmin(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return nil, err
	}
	if err := r.documents.OrderStartHere(ctx, in.WorkspaceID, in.IDs); err != nil {
		return nil, startHereError(ctx, err)
	}
	return nil, nil
}

// RegisterStartHereRoutes registers the "Start here" routes, before the
// document routes so their literal paths win over `/{document_id}`.
func (r *Resources) RegisterStartHereRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/start-here", r.HandleGetStartHere,
		route.WithResponse(http.StatusOK, &StartHereOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The pinned pages")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the pages to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the pages the workspace admins pinned for newcomers that the caller can open, not trashed, in pin order, each with its labels. A trashed page leaves the list and comes back when restored. Workspace admins add all=true to list every pinned page, trashed or not visible to them included, with trashed set (403 for others).",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/start-here/order", r.HandlePutStartHereOrder,
		route.WithDecodeBody(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Order the pages to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Orders the pinned pages: the ids given come first in this order, the others keep their order after them. Each must be pinned (trashed ones included) and given once (422 otherwise). Workspace admins only.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/start-here", r.HandlePutStartHere,
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such page in the workspace, or a trashed one")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Pin a page to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Pins a page for newcomers, last; a page pinned already stays where it is. Pages only: 422 for a task or milestone description. 50 pages a workspace at most (422 beyond). Workspace admins only.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/start-here", r.HandleDeleteStartHere,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unpin a page to read first")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Unpins a page; nothing happens when it is not pinned. Workspace admins only.",
		)),
	)
}

// requireStartHereAdmin requires a workspace admin reaching the documents
// base.
func (r *Resources) requireStartHereAdmin(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) error {
	if err := r.requireBase(ctx, in); err != nil {
		return err
	}
	admin, err := in.Workspace.IsAdmin(ctx, in.Session.User)
	if err != nil {
		return fmt.Errorf("failed to check workspace admin: %w", err)
	}
	if !admin {
		return resterrors.NewForbidden(locale.Get(ctx).Get("only a workspace admin can pin the pages to read first"))
	}
	return nil
}

// startHereError maps the errors of the "Start here" pages.
func startHereError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrNotPage):
		return resterrors.NewInvalidRequest(loc.Get("only pages can be pinned to read first"))
	case errors.Is(err, docsModule.ErrTooManyStartHere):
		return resterrors.NewInvalidRequest(loc.Get("at most 50 pages can be pinned to read first"))
	case errors.Is(err, docsModule.ErrInvalidStartHereOrder):
		restErr := resterrors.NewInvalidRequest(loc.Get("list pinned pages, each once"))
		restErr.FieldError("ids", loc.Get("list pinned pages, each once"))
		return restErr
	}
	return documentError(ctx, err)
}

// startHereOutput is the output of pages to read first, with the caller's
// access level and labels.
func (r *Resources) startHereOutput(
	ctx context.Context,
	workspace types.IDV7,
	viewer docsModule.Viewer,
	pages []docsModule.StartHerePage,
) (StartHereOutput, error) {
	out := StartHereOutput{List: make([]StartHerePageOutput, 0, len(pages))}
	if len(pages) == 0 {
		return out, nil
	}
	docs := make([]docsModule.Document, 0, len(pages))
	for _, p := range pages {
		docs = append(docs, p.Document)
	}
	levels, err := r.documents.DocumentLevels(ctx, workspace, viewer, docs)
	if err != nil {
		return StartHereOutput{}, fmt.Errorf("failed to resolve document access: %w", err)
	}
	categories, err := r.documents.LabelCategories(ctx, workspace)
	if err != nil {
		return StartHereOutput{}, fmt.Errorf("failed to list label categories: %w", err)
	}
	for _, p := range pages {
		out.List = append(out.List, StartHerePageOutput{
			DocumentOutput: r.documentOutput(ctx, p.Document, levels[p.ID]),
			Labels:         labelsrest.Labels(p.Labels, categories),
			Trashed:        p.TrashedAt != nil,
		})
	}
	return out, nil
}
