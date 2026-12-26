package documents

import (
	"context"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetDocuments lists the pages the caller can view, by name: those
// linked to a project or a task, or matching a name.
func (r *Resources) HandleGetDocuments(ctx context.Context, in ListInput) (route.Response, error) {
	if err := r.requireBase(ctx, in.AuthenticatedWorkspaceUser); err != nil {
		return route.Response{}, err
	}
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	params := docsModule.ListParams{Workspace: in.WorkspaceID, Viewer: &viewer, Limit: in.Limit(), Offset: in.Offset()}
	if in.Project.Valid {
		params.Project = &in.Project.IDV7
	}
	if in.Task.Valid {
		params.Task = &in.Task.IDV7
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	if in.Status != "" {
		params.Status = new(docsModule.Status(in.Status))
	}
	if params.Labels, err = labelsrest.Filter(
		in.Labels, in.HasLabel, in.HasLabelValue, r.categoriesOf(ctx, in.WorkspaceID),
	); err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	if in.Reviewer.Valid {
		params.Reviewer = &in.Reviewer.IDV7
	}
	list, total, err := r.documents.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list documents: %w", err)
	}
	levels, err := r.documents.DocumentLevels(ctx, in.WorkspaceID, viewer, list)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to resolve document access: %w", err)
	}
	out := slicesteroid.Map(list, func(d docsModule.Document) DocumentOutput {
		return r.documentOutput(ctx, d, levels[d.ID])
	})
	resp, restErr := route.MakePaginatedResponse(ctx, ListOutput{List: out}, int64(len(out)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandlePostDocument creates a page, last of its folder, owned by the
// caller. It needs the edit level on the folder. A page created in a
// project's folder is linked to the project.
func (r *Resources) HandlePostDocument(ctx context.Context, in PostDocumentInput) (route.Response, error) {
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, in.Folder, docsModule.LevelEdit); err != nil {
		return route.Response{}, err
	}
	d, err := r.createPage(ctx, in)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.details(ctx, d, docsModule.LevelManage, http.StatusCreated)
}

// createPage creates a page, from a template the caller views when given.
func (r *Resources) createPage(ctx context.Context, in PostDocumentInput) (docsModule.Document, error) {
	params := docsModule.CreateParams{
		Workspace: in.WorkspaceID, Folder: in.Folder, Name: in.Name, Actor: &in.Session.User,
	}
	if !in.Template.Valid {
		return r.documents.Create(ctx, params)
	}
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.Template.IDV7, docsModule.LevelView); err != nil {
		return docsModule.Document{}, err
	}
	if err := r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceTemplates); err != nil {
		return docsModule.Document{}, err
	}
	return r.documents.CreateFromTemplate(ctx, params, in.Template.IDV7)
}

// HandleGetDocument returns a document with its owners and links.
func (r *Resources) HandleGetDocument(ctx context.Context, in DocumentInput) (route.Response, error) {
	d, level, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView)
	if err != nil {
		return route.Response{}, err
	}
	return r.details(ctx, d, level, http.StatusOK)
}

// HandlePatchDocument renames a page. It needs the edit level.
func (r *Resources) HandlePatchDocument(ctx context.Context, in PatchDocumentInput) (route.Response, error) {
	d, level, err := r.loadDocument(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit)
	if err != nil {
		return route.Response{}, err
	}
	if !d.IsPage() {
		// Descriptions are named after their task or milestone.
		return route.Response{}, documentError(ctx, docsModule.ErrNoSuchDocument)
	}
	if d.TrashedAt != nil {
		return route.Response{}, documentError(ctx, docsModule.ErrTrashed)
	}
	if d, err = r.documents.Update(
		ctx,
		d.ID,
		docsModule.UpdateParams{Name: in.Name, Actor: &in.Session.User},
	); err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.details(ctx, d, level, http.StatusOK)
}

// HandleMoveDocument moves a page to another home folder. It needs the
// manage level on the page, and the edit level on the folder.
func (r *Resources) HandleMoveDocument(ctx context.Context, in MoveDocumentInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage); err != nil {
		return route.Response{}, err
	}
	if _, err := r.requireFolder(ctx, in.AuthenticatedWorkspaceUser, in.Folder, docsModule.LevelEdit); err != nil {
		return route.Response{}, err
	}
	d, err := r.documents.Move(ctx, in.WorkspaceID, in.DocumentID, in.Folder, position(in.After, in.Before),
		&in.Session.User)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.detailsWithLevel(ctx, in.AuthenticatedWorkspaceUser, d, http.StatusOK)
}

// HandleDeleteDocument moves a page to the trash. It needs the manage
// level.
func (r *Resources) HandleDeleteDocument(ctx context.Context, in DocumentInput) (http.Header, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage); err != nil {
		return nil, err
	}
	if err := r.documents.Trash(ctx, in.WorkspaceID, in.DocumentID, &in.Session.User); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleRestoreDocument brings a page back from the trash. It needs the
// manage level.
func (r *Resources) HandleRestoreDocument(ctx context.Context, in DocumentInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelManage); err != nil {
		return route.Response{}, err
	}
	d, err := r.documents.Restore(ctx, in.WorkspaceID, in.DocumentID)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return r.detailsWithLevel(ctx, in.AuthenticatedWorkspaceUser, d, http.StatusOK)
}

// MaxBacklinks is how many documents referencing a page
// [Resources.HandleGetBacklinks] reads, before keeping those the caller
// sees.
const MaxBacklinks = 500

// HandleGetBacklinks lists the documents the caller sees whose latest
// version mentions or links a page, by name.
func (r *Resources) HandleGetBacklinks(ctx context.Context, in BacklinksInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return route.Response{}, err
	}
	docs, _, err := r.documents.ReferencingDocuments(ctx, docsModule.ReferencingParams{
		Workspace: in.WorkspaceID, Kind: docsModule.ReferencePage, Target: in.DocumentID, Limit: MaxBacklinks,
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list backlinks: %w", err)
	}
	levels, err := r.documentLevels(ctx, in.AuthenticatedWorkspaceUser, docs)
	if err != nil {
		return route.Response{}, err
	}
	visible := make([]DocumentOutput, 0, len(docs))
	for _, d := range docs {
		if level := levels[d.ID]; level >= docsModule.LevelView && d.ID != in.DocumentID {
			visible = append(visible, r.documentOutput(ctx, d, level))
		}
	}
	total := int64(len(visible))
	start := min(int(in.Offset()), len(visible))
	end := len(visible)
	if limit := int(in.Limit()); limit > 0 {
		end = min(start+limit, len(visible))
	}
	page := visible[start:end]
	resp, restErr := route.MakePaginatedResponse(ctx, ListOutput{List: page}, int64(len(page)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterDocumentRoutes registers the page routes.
func (r *Resources) RegisterDocumentRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	conflict := route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
		"The page or its folder is in the trash, or in an archived project"))
	rest.AddRoute(s, ResourceID, http.MethodGet, "", r.HandleGetDocuments,
		route.WithPagination(),
		route.WithPaginatedResponse(&ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Pages, by name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List pages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"List the pages of the session workspace, not trashed, by name: those linked to a project or a task, or matching a name.",
		)),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePostDocument,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&DocumentDetailsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created page"),
		),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"No documents base, or the plan's documents quota is reached")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create page")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Create a page in a folder (or at the root), last of it, owned by the caller, with an empty first version. A page created in a project's folder is linked to the project.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}", r.HandleGetDocument,
		route.WithResponse(http.StatusOK, &DocumentDetailsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The document")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get document")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"A page, or a task or milestone description, with its owners and the folders, projects and tasks it is linked to. A description follows its project's access.",
		)),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/backlinks", r.HandleGetBacklinks,
		route.WithPagination(),
		route.WithPaginatedResponse(&ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"Documents referencing the page, by name")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List backlinks")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"List the documents, not trashed, whose latest version mentions the page or links it as a block, among those the caller sees, by name. Task and milestone descriptions are included.",
		)),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{document_id}", r.HandlePatchDocument,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &DocumentDetailsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Renamed page")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Rename page")),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/move", r.HandleMoveDocument,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &DocumentDetailsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Moved page")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Move page")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Move a page to another home folder (or to the root), right after the `after` sibling and before the `before` one, last with neither. It stays linked into the folders of its projects.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}", r.HandleDeleteDocument,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Moved to the trash")),
		conflict,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Trash page")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/restore", r.HandleRestoreDocument,
		route.WithResponse(http.StatusOK, &DocumentDetailsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Restored page")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Restore page")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Bring a page back from the trash, into its home folder, or to the root when that folder is gone or in the trash.",
		)),
	)
}

// details returns a document with its owners and links, and the caller's
// level.
func (r *Resources) details(
	ctx context.Context,
	d docsModule.Document,
	level docsModule.Level,
	status int,
) (route.Response, error) {
	out := DocumentDetailsOutput{
		DocumentOutput: r.documentOutput(ctx, d, level),
		Owners:         []types.IDV7{}, Folders: []types.IDV7{}, Projects: []types.IDV7{}, Tasks: []types.IDV7{},
	}
	if d.IsPage() {
		owners, err := r.documents.Owners(ctx, d.ID)
		if err != nil {
			return route.Response{}, fmt.Errorf("failed to read owners: %w", err)
		}
		links, err := r.documents.Links(ctx, d.ID)
		if err != nil {
			return route.Response{}, fmt.Errorf("failed to read links: %w", err)
		}
		out.Owners = nonNil(owners)
		out.Folders = nonNil(links.Folders)
		out.Projects = nonNil(links.Projects)
		out.Tasks = nonNil(links.Tasks)
		live, err := r.documents.LiveWriting(ctx, d.ID)
		if err != nil {
			return route.Response{}, fmt.Errorf("failed to read the live writing: %w", err)
		}
		out.Live = getLiveOutput(live)
	}
	return route.Response{StatusCode: status, Response: out}, nil
}

// detailsWithLevel returns a document's details with the caller's level,
// resolved again after a change that may move it.
func (r *Resources) detailsWithLevel(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	d docsModule.Document,
	status int,
) (route.Response, error) {
	level, err := r.documentLevel(ctx, in, d)
	if err != nil {
		return route.Response{}, err
	}
	return r.details(ctx, d, level, status)
}

// loadPage returns a page of the session workspace on which the caller has
// at least `minLevel`; descriptions are not in the tree.
func (r *Resources) loadPage(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	id types.IDV7,
	minLevel docsModule.Level,
) (docsModule.Document, docsModule.Level, error) {
	d, level, err := r.loadDocument(ctx, in, id, minLevel)
	if err != nil {
		return docsModule.Document{}, docsModule.LevelNone, err
	}
	if !d.IsPage() {
		return docsModule.Document{}, docsModule.LevelNone, documentError(ctx, docsModule.ErrNoSuchDocument)
	}
	return d, level, nil
}

// nonNil returns an empty list instead of nil, for JSON.
func nonNil(ids []types.IDV7) []types.IDV7 {
	if ids == nil {
		return []types.IDV7{}
	}
	return ids
}
