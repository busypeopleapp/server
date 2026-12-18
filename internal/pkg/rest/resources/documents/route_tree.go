package documents

import (
	"context"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTree returns one level of the tree: the folders and pages of a
// folder, or of the root, that the caller can view.
func (r *Resources) HandleGetTree(ctx context.Context, in TreeInput) (route.Response, error) {
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, in.Folder, docsModule.LevelView); err != nil {
		return route.Response{}, err
	}
	folders, docs, err := r.documents.Children(ctx, in.WorkspaceID, in.Folder)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	folderOut, err := r.visibleFolders(ctx, in.AuthenticatedWorkspaceUser, folders)
	if err != nil {
		return route.Response{}, err
	}
	levels, err := r.documentLevels(
		ctx,
		in.AuthenticatedWorkspaceUser,
		slicesteroid.Map(docs, func(d docsModule.TreeDocument) docsModule.Document { return d.Document }),
	)
	if err != nil {
		return route.Response{}, err
	}
	docOut := make([]TreeDocumentOutput, 0, len(docs))
	for _, d := range docs {
		if level := levels[d.ID]; level >= docsModule.LevelView {
			docOut = append(
				docOut,
				TreeDocumentOutput{DocumentOutput: r.documentOutput(ctx, d.Document, level), IsLink: d.IsLink},
			)
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: TreeOutput{Folders: folderOut, Documents: docOut}}, nil
}

// HandleGetFolderPath returns a folder's ancestors, from the root.
func (r *Resources) HandleGetFolderPath(ctx context.Context, in FolderInput) (route.Response, error) {
	folder := types.NewNullIDV7FromIDV7(&in.FolderID)
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, folder, docsModule.LevelView); err != nil {
		return route.Response{}, err
	}
	return r.path(ctx, in.AuthenticatedWorkspaceUser, folder)
}

// HandleGetDocumentPath returns the folders above a page's home, from the
// root.
func (r *Resources) HandleGetDocumentPath(ctx context.Context, in DocumentInput) (route.Response, error) {
	d, _, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView)
	if err != nil {
		return route.Response{}, err
	}
	return r.path(ctx, in.AuthenticatedWorkspaceUser, d.Folder)
}

// HandleGetShared lists what the caller reaches outside their tree: the
// folders and pages they see whose parent folder they do not.
func (r *Resources) HandleGetShared(ctx context.Context, in SharedInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	items, err := r.documents.Shared(ctx, docsModule.SharedParams{
		Workspace: in.WorkspaceID, Viewer: viewer, Limit: in.Limit(), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list shared items: %w", err)
	}
	out := SharedOutput{
		Folders: slicesteroid.Map(items.Folders, func(f docsModule.Folder) FolderOutput {
			return getFolderOutput(f, items.Levels[f.ID])
		}),
		Documents: slicesteroid.Map(items.Documents, func(d docsModule.Document) DocumentOutput {
			return r.documentOutput(ctx, d, items.Levels[d.ID])
		}),
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.Documents)), in.Offset(), items.Total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterTreeRoutes registers the tree and path routes.
func (r *Resources) RegisterTreeRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/shared", r.HandleGetShared,
		route.WithPagination(),
		route.WithPaginatedResponse(&SharedOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"Folders and pages shared with the caller outside their tree")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Shared with me")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"List what the caller reaches outside their tree: the folders and pages, not trashed, they see while they do not see the folder above them (a page's home). Folders come all at once, by name; pages by name, a page at a time (the pagination counts pages). Empty for workspace admins, who see every folder.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/tree", r.HandleGetTree,
		route.WithResponse(http.StatusOK, &TreeOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "One level of the tree")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a folder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"One level of the documents tree: the subfolders and pages of a folder (or of the root), in order. A page linked into the folder has is_link set; its home folder is its folder. Folders tell whether they have children, and whether they are read-only (in an archived project).",
		)),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/folders/{folder_id}/path",
		r.HandleGetFolderPath,
		route.WithResponse(
			http.StatusOK,
			&PathOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Folders from the root down"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a folder's path")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{document_id}/path",
		r.HandleGetDocumentPath,
		route.WithResponse(
			http.StatusOK,
			&PathOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Folders from the root down"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a page's path")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"The folders above a page's home, from the root, for breadcrumbs and deep links; empty at the root.")),
		route.WithScope("pages:read"),
	)
}

// path returns the folders from the root down to a folder (null: none),
// leaving out those the caller cannot view.
func (r *Resources) path(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	folder types.NullIDV7,
) (route.Response, error) {
	out := PathOutput{List: []FolderOutput{}}
	if folder.Valid {
		folders, err := r.documents.Path(ctx, in.WorkspaceID, folder.IDV7)
		if err != nil {
			return route.Response{}, documentError(ctx, err)
		}
		if out.List, err = r.visibleFolders(ctx, in, folders); err != nil {
			return route.Response{}, err
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// visibleFolders returns the outputs of the folders the caller can view.
func (r *Resources) visibleFolders(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	folders []docsModule.Folder,
) ([]FolderOutput, error) {
	out := make([]FolderOutput, 0, len(folders))
	if len(folders) == 0 {
		return out, nil
	}
	viewer, err := r.viewer(ctx, in)
	if err != nil {
		return nil, err
	}
	levels, err := r.documents.FolderLevels(
		ctx,
		in.WorkspaceID,
		viewer,
		slicesteroid.Map(folders, func(f docsModule.Folder) types.IDV7 { return f.ID }),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve folder access: %w", err)
	}
	for _, f := range folders {
		if level := levels[f.ID]; level >= docsModule.LevelView {
			out = append(out, getFolderOutput(f, level))
		}
	}
	return out, nil
}

// position is where to place an item among its siblings.
func position(after, before types.NullIDV7) docsModule.Position {
	var p docsModule.Position
	if after.Valid {
		p.After = &after.IDV7
	}
	if before.Valid {
		p.Before = &before.IDV7
	}
	return p
}
