package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetFavorites lists the caller's favorite pages they still see.
func (r *Resources) HandleGetFavorites(ctx context.Context, in WorkspaceDocumentsInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	docs, err := r.documents.Favorites(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list favorites: %w", err)
	}
	levels, err := r.documentLevels(ctx, in.AuthenticatedWorkspaceUser, docs)
	if err != nil {
		return route.Response{}, err
	}
	out := ListOutput{List: []DocumentOutput{}}
	for _, d := range docs {
		if level := levels[d.ID]; level >= docsModule.LevelView {
			out.List = append(out.List, r.documentOutput(ctx, d, level))
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutFavorite adds a page to the caller's favorites. It needs the
// view level.
func (r *Resources) HandlePutFavorite(ctx context.Context, in DocumentInput) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return nil, err
	}
	if err := r.documents.AddFavorite(ctx, in.WorkspaceID, in.Session.User, in.DocumentID); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleDeleteFavorite removes a page from the caller's favorites.
func (r *Resources) HandleDeleteFavorite(ctx context.Context, in DocumentInput) (http.Header, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return nil, err
	}
	if err := r.documents.RemoveFavorite(ctx, in.Session.User, in.DocumentID); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandlePostOpened records the caller opened a page. It needs the view
// level.
func (r *Resources) HandlePostOpened(ctx context.Context, in DocumentInput) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return nil, err
	}
	if err := r.documents.Opened(ctx, in.WorkspaceID, in.Session.User, in.DocumentID); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleGetRecents lists the pages the caller opened lately and still
// sees.
func (r *Resources) HandleGetRecents(ctx context.Context, in WorkspaceDocumentsInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	recents, err := r.documents.Recents(ctx, in.WorkspaceID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list opened pages: %w", err)
	}
	docs := make([]docsModule.Document, len(recents))
	for idx, d := range recents {
		docs[idx] = d.Document
	}
	levels, err := r.documentLevels(ctx, in.AuthenticatedWorkspaceUser, docs)
	if err != nil {
		return route.Response{}, err
	}
	out := RecentsOutput{List: []RecentDocumentOutput{}}
	for _, d := range recents {
		if level := levels[d.ID]; level >= docsModule.LevelView {
			out.List = append(out.List, RecentDocumentOutput{
				DocumentOutput: r.documentOutput(ctx, d.Document, level), OpenedAt: d.OpenedAt,
			})
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleGetTrash lists the trashed pages and folders the caller manages.
func (r *Resources) HandleGetTrash(ctx context.Context, in WorkspaceDocumentsInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	trash, err := r.managedTrash(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	out := TrashOutput{Documents: []DocumentOutput{}, Folders: []FolderOutput{}}
	for _, d := range trash.documents {
		out.Documents = append(out.Documents, r.documentOutput(ctx, d, docsModule.LevelManage))
	}
	for _, f := range trash.folders {
		out.Folders = append(out.Folders, getFolderOutput(f, docsModule.LevelManage))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePurgeTrash deletes trashed pages and folders the caller manages
// for good, those listed or all of them: a folder goes with its subfolders
// and the pages in them. Items it cannot delete are skipped, with why.
func (r *Resources) HandlePurgeTrash(ctx context.Context, in PurgeTrashInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	if !in.All && len(in.Documents) == 0 && len(in.Folders) == 0 {
		return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("list items to delete, or set all"))
	}
	trash, err := r.managedTrash(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	docs, folders, skipped := trash.targets(in)
	purged, err := r.documents.PurgeItems(ctx, in.WorkspaceID, docs, folders, &in.Session.User)
	out := PurgedTrashOutput{
		Documents: purged.Documents, Folders: purged.Folders, Skipped: skipped, More: in.All && trash.full,
	}
	for _, s := range purged.Skipped {
		out.Skipped = append(out.Skipped, SkippedItemOutput{ID: s.ID, Kind: s.Kind, Reason: s.Reason})
	}
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePurgeDocument deletes a trashed page for good. It needs the manage
// level.
func (r *Resources) HandlePurgeDocument(ctx context.Context, in DocumentInput) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage); err != nil {
		return nil, err
	}
	if err := r.documents.Purge(ctx, in.WorkspaceID, in.DocumentID, &in.Session.User); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// RegisterNavigationRoutes registers the favorites, recents and trash
// routes.
func (r *Resources) RegisterNavigationRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/favorites",
		r.HandleGetFavorites,
		route.WithResponse(
			http.StatusOK,
			&ListOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Favorite pages, newest first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my favorite pages")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/favorite", r.HandlePutFavorite,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a page to my favorites")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/favorite", r.HandleDeleteFavorite,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a page from my favorites")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/{document_id}/opened", r.HandlePostOpened,
		route.WithAllowedInReadOnly(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Record that I opened a page")),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/recent",
		r.HandleGetRecents,
		route.WithResponse(
			http.StatusOK,
			&RecentsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Pages, latest opened first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the pages I opened lately")),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/trash", r.HandleGetTrash,
		route.WithResponse(http.StatusOK, &TrashOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The trash")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the trash")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the trashed pages and folders the caller manages. They are deleted for good after the workspace's trash retention (documents.trash_retention_days).",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/trash/purge",
		r.HandlePurgeTrash,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&PurgedTrashOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "What was deleted, and left"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete trashed items for good")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Deletes trashed pages and folders for good: those listed (100 of each at most), or with all every one the caller manages, which empties the trash a workspace admin sees. A folder goes with its subfolders and the pages in them. Items not in the trash, not managed by the caller, or already gone are skipped and listed with why; the others are deleted one by one, with document.deleted and folder.deleted live events.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/purge", r.HandlePurgeDocument,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a trashed page for good")),
	)
}

// managedTrash is the part of a workspace's trash a member manages.
type managedTrash struct {
	documents []docsModule.Document
	folders   []docsModule.Folder
	// trashed are every trashed item's id, managed or not.
	trashed map[types.IDV7]bool
	// full tells the trash held more than one read returns.
	full bool
}

// managedTrash reads the trash of the caller's workspace, keeping what
// they manage.
func (r *Resources) managedTrash(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) (managedTrash, error) {
	trash, err := r.documents.Trashed(ctx, in.WorkspaceID)
	if err != nil {
		return managedTrash{}, fmt.Errorf("failed to list the trash: %w", err)
	}
	docLevels, err := r.documentLevels(ctx, in, trash.Documents)
	if err != nil {
		return managedTrash{}, err
	}
	viewer, err := r.viewer(ctx, in)
	if err != nil {
		return managedTrash{}, err
	}
	folderIDs := make([]types.IDV7, len(trash.Folders))
	for idx, f := range trash.Folders {
		folderIDs[idx] = f.ID
	}
	folderLevels, err := r.documents.FolderLevels(ctx, in.WorkspaceID, viewer, folderIDs)
	if err != nil {
		return managedTrash{}, fmt.Errorf("failed to resolve folder access: %w", err)
	}
	out := managedTrash{
		trashed: map[types.IDV7]bool{},
		full:    len(trash.Documents) >= docsModule.MaxTrashRead || len(trash.Folders) >= docsModule.MaxTrashRead,
	}
	for _, d := range trash.Documents {
		out.trashed[d.ID] = true
		if docLevels[d.ID] >= docsModule.LevelManage {
			out.documents = append(out.documents, d)
		}
	}
	for _, f := range trash.Folders {
		out.trashed[f.ID] = true
		if folderLevels[f.ID] >= docsModule.LevelManage {
			out.folders = append(out.folders, f)
		}
	}
	return out, nil
}

// targets are the pages and folders a purge deletes: every managed one
// with all, else those listed the caller manages, the others skipped.
func (t managedTrash) targets(in PurgeTrashInput) ([]types.IDV7, []types.IDV7, []SkippedItemOutput) {
	managedDocs := slicesteroid.Map(t.documents, func(d docsModule.Document) types.IDV7 { return d.ID })
	managedFolders := slicesteroid.Map(t.folders, func(f docsModule.Folder) types.IDV7 { return f.ID })
	if in.All {
		return managedDocs, managedFolders, []SkippedItemOutput{}
	}
	skipped := []SkippedItemOutput{}
	pick := func(ids, managed []types.IDV7, kind string) []types.IDV7 {
		var out []types.IDV7
		for _, id := range ids {
			switch {
			case slices.Contains(managed, id):
				if !slices.Contains(out, id) {
					out = append(out, id)
				}
			case t.trashed[id]:
				skipped = append(skipped, SkippedItemOutput{ID: id, Kind: kind, Reason: skipNotAllowed})
			default:
				skipped = append(skipped, SkippedItemOutput{ID: id, Kind: kind, Reason: docsModule.SkipNotTrashed})
			}
		}
		return out
	}
	docs := pick(in.Documents, managedDocs, "page")
	folders := pick(in.Folders, managedFolders, "folder")
	return docs, folders, skipped
}

// skipNotAllowed is a trashed item the caller does not manage.
const skipNotAllowed = "not_allowed"

// navigationError maps the trash and feature errors.
func navigationError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, docsModule.ErrNotTrashed):
		return resterrors.NewConflict(locale.Get(ctx).Get("move the page to the trash first"))
	case errors.Is(err, docsModule.ErrNotAllowed):
		return resterrors.NewPlanLimit(locale.Get(ctx).Get("this feature is off in the workspace, or not in its plan"))
	}
	return nil
}

// HandleGetTemplates lists the templates the caller sees, by name.
func (r *Resources) HandleGetTemplates(ctx context.Context, in WorkspaceDocumentsInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	docs, err := r.documents.Templates(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list templates: %w", err)
	}
	levels, err := r.documentLevels(ctx, in.AuthenticatedWorkspaceUser, docs)
	if err != nil {
		return route.Response{}, err
	}
	out := ListOutput{List: []DocumentOutput{}}
	for _, d := range docs {
		if level := levels[d.ID]; level >= docsModule.LevelView {
			out.List = append(out.List, r.documentOutput(ctx, d, level))
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutTemplate flags a page as a template, or no longer. It needs the
// manage level.
func (r *Resources) HandlePutTemplate(ctx context.Context, in PutTemplateInput) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage); err != nil {
		return nil, err
	}
	if err := r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceTemplates); err != nil {
		return nil, err
	}
	if err := r.documents.SetTemplate(ctx, in.WorkspaceID, in.DocumentID, in.Template, &in.Session.User); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleGetFollow tells whether the caller follows a page. It needs the
// view level.
func (r *Resources) HandleGetFollow(ctx context.Context, in DocumentInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return route.Response{}, err
	}
	following, err := r.documents.Following(ctx, in.DocumentID, in.Session.User)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read whether the caller follows a page: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: FollowOutput{Following: following}}, nil
}

// HandlePutFollow makes the caller follow a page. It needs the view level.
func (r *Resources) HandlePutFollow(ctx context.Context, in DocumentInput) (http.Header, error) {
	return r.follow(ctx, in, true)
}

// HandleDeleteFollow makes the caller stop following a page.
func (r *Resources) HandleDeleteFollow(ctx context.Context, in DocumentInput) (http.Header, error) {
	return r.follow(ctx, in, false)
}

// RegisterTemplateRoutes registers the templates and following routes.
func (r *Resources) RegisterTemplateRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/templates", r.HandleGetTemplates,
		route.WithResponse(http.StatusOK, &ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Templates, by name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List templates")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/template", r.HandlePutTemplate,
		route.WithDecodeBody(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Flag a page as a template")),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/follow", r.HandleGetFollow,
		route.WithResponse(http.StatusOK, &FollowOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Whether I follow it")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Tell whether I follow a page")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/follow", r.HandlePutFollow,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Follow a page")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Followers are notified when others change the page, once an hour at most.")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/follow", r.HandleDeleteFollow,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Stop following a page")),
	)
}

// follow makes the caller follow a page or stop.
func (r *Resources) follow(ctx context.Context, in DocumentInput, follow bool) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return nil, err
	}
	if err := r.documents.Follow(ctx, in.WorkspaceID, in.DocumentID, in.Session.User, follow); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleImport creates a page from Markdown or HTML, last of its folder,
// owned by the caller. It needs the edit level on the folder.
func (r *Resources) HandleImport(ctx context.Context, in ImportInput) (route.Response, error) {
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, in.Folder, docsModule.LevelEdit); err != nil {
		return route.Response{}, err
	}
	if err := r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceImports); err != nil {
		return route.Response{}, err
	}
	d, err := r.documents.Import(ctx, docsModule.ImportParams{
		Workspace: in.WorkspaceID, Folder: in.Folder, Name: in.Name, Format: docsModule.ImportFormat(in.Format),
		Content: in.Content, Actor: &in.Session.User,
	})
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.details(ctx, d, docsModule.LevelManage, http.StatusCreated)
}

// RegisterImportRoutes registers the import route.
func (r *Resources) RegisterImportRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/import", r.HandleImport,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &DocumentDetailsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The page")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Import a page from Markdown or HTML")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Creates a page from Markdown (with tables, strikethrough and task lists) or HTML. Headings deeper than 3 become level 3; images become links; what pages cannot hold becomes text or is left out.",
		)),
	)
}

// importError maps the import errors.
func importError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrEmptyImport):
		return resterrors.NewInvalidRequest(loc.Get("nothing to import"))
	case errors.Is(err, docsModule.ErrInvalidImport):
		return resterrors.NewInvalidRequest(loc.Get("invalid import"))
	}
	return nil
}
