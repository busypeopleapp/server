package documents

import (
	"context"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetDocumentAccess returns the access of a page. An integration
// needs the manage level, as to change it.
func (r *Resources) HandleGetDocumentAccess(ctx context.Context, in DocumentInput) (route.Response, error) {
	_, level, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, readAccessLevel(ctx))
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.documents.DocumentAccess(ctx, in.WorkspaceID, in.DocumentID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getAccessOutput(list, level)}, nil
}

// HandlePutDocumentAccess replaces the access set by users on a page. It
// needs the manage level.
func (r *Resources) HandlePutDocumentAccess(ctx context.Context, in PutDocumentAccessInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage); err != nil {
		return route.Response{}, err
	}
	entries, err := newEntries(ctx, in.Entries)
	if err != nil {
		return route.Response{}, err
	}
	if err = r.documents.SetDocumentAccess(
		ctx, in.WorkspaceID, in.DocumentID, in.Restricted, entries, &in.Session.User,
	); err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	d, level, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelNone)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.documents.DocumentAccess(ctx, in.WorkspaceID, d.ID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getAccessOutput(list, level)}, nil
}

// HandleGetFolderAccess returns the access of a folder. An integration
// needs the manage level, as to change it.
func (r *Resources) HandleGetFolderAccess(ctx context.Context, in FolderInput) (route.Response, error) {
	level, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		readAccessLevel(ctx),
	)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.documents.FolderAccess(ctx, in.WorkspaceID, in.FolderID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getAccessOutput(list, level)}, nil
}

// HandlePutFolderAccess replaces the access set by users on a folder. It
// needs the manage level.
func (r *Resources) HandlePutFolderAccess(ctx context.Context, in PutFolderAccessInput) (route.Response, error) {
	if _, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		docsModule.LevelManage,
	); err != nil {
		return route.Response{}, err
	}
	entries, err := newEntries(ctx, in.Entries)
	if err != nil {
		return route.Response{}, err
	}
	if err = r.documents.SetFolderAccess(
		ctx, in.WorkspaceID, in.FolderID, in.Restricted, entries, &in.Session.User,
	); err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	level, err := r.folderLevel(ctx, in.AuthenticatedWorkspaceUser, in.FolderID)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.documents.FolderAccess(ctx, in.WorkspaceID, in.FolderID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getAccessOutput(list, level)}, nil
}

// RegisterAccessRoutes registers the access routes of pages and folders.
func (r *Resources) RegisterAccessRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	forbidden := route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
		"The caller does not manage it, or the workspace has no documents base"))
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/access", r.HandleGetDocumentAccess,
		route.WithResponse(http.StatusOK, &AccessOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The page's access")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get page access")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The access entries of a page, those it inherits from its folders unless it is restricted, and the caller's level. Owners and workspace admins manage it whatever the entries say. An integration needs the manage level.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{document_id}/access", r.HandlePutDocumentAccess,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &AccessOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The page's new access")),
		forbidden,
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The page is in the trash or in an archived project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set page access")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Replace the entries set by users on a page, and whether it is restricted (it then stops inheriting its home folder's access). Entries from a project link stay. Needs the manage level.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/folders/{folder_id}/access", r.HandleGetFolderAccess,
		route.WithResponse(http.StatusOK, &AccessOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The folder's access")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get folder access")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The access entries of a folder, those it inherits from its parents unless it is restricted, and the caller's level. The /projects folder has none: the members of any project view it; nor has /integrations, for the workspace admins only. An integration needs the manage level.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/folders/{folder_id}/access", r.HandlePutFolderAccess,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &AccessOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The folder's new access")),
		forbidden,
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The folder is /projects or /integrations, in the trash or in an archived project, or a project's or an integration's folder made unrestricted",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set folder access")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Replace the entries set by users on a folder, and whether it is restricted (it then stops inheriting its parent's access). A project's folder stays restricted and keeps its system entries: its members edit it, its admins manage it. So does an integration's folder, which its bot manages. Needs the manage level.",
		)),
		route.WithScope("pages:write"),
	)
}

// readAccessLevel is the level reading an access list takes: an integration
// only reads those it may change.
func readAccessLevel(ctx context.Context) docsModule.Level {
	if auth.IsIntegration(ctx) {
		return docsModule.LevelManage
	}
	return docsModule.LevelView
}

// newEntries maps the access entries to set.
func newEntries(ctx context.Context, in []AccessEntryInput) ([]docsModule.NewEntry, error) {
	out := make([]docsModule.NewEntry, 0, len(in))
	for _, e := range in {
		level, err := docsModule.ParseLevel(e.Level)
		if err != nil {
			return nil, documentError(ctx, docsModule.ErrInvalidEntry)
		}
		out = append(out, docsModule.NewEntry{Principal: docsModule.Principal(e.Principal), ID: e.ID, Level: level})
	}
	return out, nil
}
