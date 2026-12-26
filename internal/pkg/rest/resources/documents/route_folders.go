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

// HandlePostFolder creates a folder, last of its parent, managed by the
// caller. It needs the edit level on the parent.
func (r *Resources) HandlePostFolder(ctx context.Context, in PostFolderInput) (route.Response, error) {
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, in.Parent, docsModule.LevelEdit); err != nil {
		return route.Response{}, err
	}
	f, err := r.documents.CreateFolder(ctx, in.WorkspaceID, in.Parent, in.Name, &in.Session.User)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.folderResponse(ctx, in.AuthenticatedWorkspaceUser, f, http.StatusCreated)
}

// HandleGetIntegrationFolder returns the folder of the integration calling.
func (r *Resources) HandleGetIntegrationFolder(ctx context.Context, in IntegrationFolderInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	f, err := r.documents.BotFolder(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getFolderOutput(f, docsModule.LevelManage)}, nil
}

// HandleGetFolder returns a folder.
func (r *Resources) HandleGetFolder(ctx context.Context, in FolderInput) (route.Response, error) {
	level, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		docsModule.LevelView,
	)
	if err != nil {
		return route.Response{}, err
	}
	f, err := r.documents.GetFolder(ctx, in.WorkspaceID, in.FolderID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getFolderOutput(f, level)}, nil
}

// HandlePatchFolder renames a folder. It needs the edit level.
func (r *Resources) HandlePatchFolder(ctx context.Context, in PatchFolderInput) (route.Response, error) {
	level, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		docsModule.LevelEdit,
	)
	if err != nil {
		return route.Response{}, err
	}
	f, err := r.documents.RenameFolder(ctx, in.WorkspaceID, in.FolderID, in.Name)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getFolderOutput(f, level)}, nil
}

// HandleMoveFolder moves a folder. It needs the manage level on it, and
// the edit level on its new parent.
func (r *Resources) HandleMoveFolder(ctx context.Context, in MoveFolderInput) (route.Response, error) {
	if _, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		docsModule.LevelManage,
	); err != nil {
		return route.Response{}, err
	}
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, in.Parent, docsModule.LevelEdit); err != nil {
		return route.Response{}, err
	}
	f, err := r.documents.MoveFolder(ctx, in.WorkspaceID, in.FolderID, in.Parent, position(in.After, in.Before))
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.folderResponse(ctx, in.AuthenticatedWorkspaceUser, f, http.StatusOK)
}

// HandleDeleteFolder moves a folder to the trash, with its subfolders and
// the pages homed in them. It needs the manage level.
func (r *Resources) HandleDeleteFolder(ctx context.Context, in FolderInput) (http.Header, error) {
	if _, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		docsModule.LevelManage,
	); err != nil {
		return nil, err
	}
	if err := r.documents.TrashFolder(ctx, in.WorkspaceID, in.FolderID, &in.Session.User); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleRestoreFolder brings a folder back from the trash. It needs the
// manage level.
func (r *Resources) HandleRestoreFolder(ctx context.Context, in FolderInput) (route.Response, error) {
	if _, err := r.requireFolder(
		ctx,
		in.AuthenticatedWorkspaceUser,
		types.NewNullIDV7FromIDV7(&in.FolderID),
		docsModule.LevelManage,
	); err != nil {
		return route.Response{}, err
	}
	f, err := r.documents.RestoreFolder(ctx, in.WorkspaceID, in.FolderID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.folderResponse(ctx, in.AuthenticatedWorkspaceUser, f, http.StatusOK)
}

// RegisterFolderRoutes registers the /folders routes.
func (r *Resources) RegisterFolderRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	conflict := route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
		"A sibling folder has the name, the folder is one of a project or an integration, in the trash, or too deep"))
	rest.AddRoute(s, ResourceID, http.MethodPost, "/folders", r.HandlePostFolder,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &FolderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Created folder")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Create a folder in another (or at the root), last of it. Its name is unique among its siblings, whatever its case. Folders nest at most 10 deep; nothing can be created directly in the projects and integrations folders.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/integration-folder", r.HandleGetIntegrationFolder,
		route.WithResponse(http.StatusOK, &FolderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The folder")),
		route.WithResponse(http.StatusNotFound, resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The caller is not an integration, or it has no folder")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get an integration's own folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The folder of the integration calling, made for its pages once it has the scope pages:write. Only its bot and the workspace admins see what it holds, until the bot shares it. The bot may create pages and folders in it.",
		)),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/folders/{folder_id}", r.HandleGetFolder,
		route.WithResponse(http.StatusOK, &FolderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The folder")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get folder")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/folders/{folder_id}", r.HandlePatchFolder,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &FolderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Renamed folder")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Rename folder")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/folders/{folder_id}/move", r.HandleMoveFolder,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &FolderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Moved folder")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Move folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Move a folder into another (or to the root), right after the `after` sibling and before the `before` one, last with neither; the server computes its rank.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/folders/{folder_id}", r.HandleDeleteFolder,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Moved to the trash")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Trash folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Move a folder to the trash, with its subfolders and the pages homed in them; pages only linked into them stay where they are.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/folders/{folder_id}/restore", r.HandleRestoreFolder,
		route.WithResponse(http.StatusOK, &FolderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Restored folder")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Restore folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Bring a folder back from the trash with what went with it, into its parent, or to the root when the parent is gone.",
		)),
	)
}

// folderResponse returns a folder with the caller's level on it, which a
// creation or a move may change.
func (r *Resources) folderResponse(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	f docsModule.Folder,
	status int,
) (route.Response, error) {
	level, err := r.folderLevel(ctx, in, f.ID)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: status, Response: getFolderOutput(f, level)}, nil
}
