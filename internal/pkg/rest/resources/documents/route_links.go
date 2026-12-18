package documents

import (
	"context"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutFolderLink links a page into a folder other than its home. It
// needs the view level on the page, and the edit level on the folder.
func (r *Resources) HandlePutFolderLink(ctx context.Context, in DocumentFolderInput) (http.Header, error) {
	return r.changeInFolder(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.FolderID, func() error {
		return r.documents.LinkFolder(ctx, in.WorkspaceID, in.DocumentID, in.FolderID, &in.Session.User)
	})
}

// HandleDeleteFolderLink unlinks a page from a folder. It needs the edit
// level on the folder.
func (r *Resources) HandleDeleteFolderLink(ctx context.Context, in DocumentFolderInput) (http.Header, error) {
	return r.changeInFolder(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.FolderID, func() error {
		return r.documents.UnlinkFolder(ctx, in.WorkspaceID, in.DocumentID, in.FolderID)
	})
}

// HandleMoveFolderLink moves where a linked page shows in a folder. It
// needs the edit level on the folder.
func (r *Resources) HandleMoveFolderLink(ctx context.Context, in MoveLinkInput) (http.Header, error) {
	return r.changeInFolder(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.FolderID, func() error {
		return r.documents.MoveLink(ctx, in.WorkspaceID, in.DocumentID, in.FolderID, position(in.After, in.Before))
	})
}

// HandlePutProjectLink links a page to a project, whose members then view
// it. It needs the manage level.
func (r *Resources) HandlePutProjectLink(ctx context.Context, in DocumentProjectInput) (http.Header, error) {
	return r.change(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage, func() error {
		return r.documents.LinkProject(ctx, in.WorkspaceID, in.DocumentID, in.ProjectID, &in.Session.User)
	})
}

// HandleDeleteProjectLink unlinks a page from a project. It needs the
// manage level.
func (r *Resources) HandleDeleteProjectLink(ctx context.Context, in DocumentProjectInput) (http.Header, error) {
	return r.change(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage, func() error {
		return r.documents.UnlinkProject(ctx, in.WorkspaceID, in.DocumentID, in.ProjectID)
	})
}

// HandlePutTaskLink links a page to a task. It needs the edit level.
func (r *Resources) HandlePutTaskLink(ctx context.Context, in DocumentTaskInput) (http.Header, error) {
	return r.change(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit, func() error {
		return r.documents.LinkTask(ctx, in.WorkspaceID, in.DocumentID, in.TaskID, &in.Session.User)
	})
}

// HandleDeleteTaskLink unlinks a page from a task. It needs the edit level.
func (r *Resources) HandleDeleteTaskLink(ctx context.Context, in DocumentTaskInput) (http.Header, error) {
	return r.change(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit, func() error {
		return r.documents.UnlinkTask(ctx, in.WorkspaceID, in.DocumentID, in.TaskID)
	})
}

// HandlePutOwner makes an active member an owner of a page. It needs the
// manage level.
func (r *Resources) HandlePutOwner(ctx context.Context, in DocumentOwnerInput) (http.Header, error) {
	return r.change(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage, func() error {
		return r.documents.AddOwner(ctx, in.WorkspaceID, in.DocumentID, in.UserID)
	})
}

// HandleDeleteOwner removes an owner of a page, who keeps at least one. It
// needs the manage level.
func (r *Resources) HandleDeleteOwner(ctx context.Context, in DocumentOwnerInput) (http.Header, error) {
	return r.change(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage, func() error {
		return r.documents.RemoveOwner(ctx, in.WorkspaceID, in.DocumentID, in.UserID)
	})
}

// RegisterLinkRoutes registers the links and owners routes.
func (r *Resources) RegisterLinkRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	done := route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Done"))
	conflict := route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
		"The page is in the trash or in an archived project, or the change is not allowed"))
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/folders/{folder_id}", r.HandlePutFolderLink,
		done, conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Link page into folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Link a page into a folder other than its home, last of it, like a symbolic link. The link gives no access: only those who can read the page see it there.",
		)),
	)
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{document_id}/folders/{folder_id}",
		r.HandleDeleteFolderLink,
		done,
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unlink page from folder")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Remove a page's link from a folder. A link a project gave goes with the project link instead.")),
	)
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{document_id}/folders/{folder_id}/move",
		r.HandleMoveFolderLink,
		route.WithDecodeBody(),
		done,
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Move page link")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Move where a linked page shows in a folder, right after the `after` sibling and before the `before` one, last with neither.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/projects/{project}", r.HandlePutProjectLink,
		done, conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Link page to project")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Link a page to a project of the workspace, which shows it in the project's folder. The project must not be archived.",
		)),
	)
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/{document_id}/projects/{project}",
		r.HandleDeleteProjectLink,
		done,
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unlink page from project")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/tasks/{task_id}", r.HandlePutTaskLink,
		done, conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Link page to task")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/tasks/{task_id}", r.HandleDeleteTaskLink,
		done, conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unlink page from task")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/owners/{user_id}", r.HandlePutOwner,
		done, conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add page owner")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/owners/{user_id}", r.HandleDeleteOwner,
		done, conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove page owner")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove an owner of a page, which keeps at least one.")),
	)
}

// change runs a change of a page, once the workspace is known to have the
// change applies a change to a page on which the caller has at least
// `minLevel`.
func (r *Resources) change(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	id types.IDV7,
	minLevel docsModule.Level,
	apply func() error,
) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in, id, minLevel); err != nil {
		return nil, err
	}
	if err := apply(); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// changeInFolder applies a change to a page's link into a folder: the
// caller views the page and edits the folder.
func (r *Resources) changeInFolder(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	id, folder types.IDV7,
	apply func() error,
) (http.Header, error) {
	if _, err := r.requireFolder(ctx, in, types.NewNullIDV7FromIDV7(&folder), docsModule.LevelEdit); err != nil {
		return nil, err
	}
	return r.change(ctx, in, id, docsModule.LevelView, apply)
}
