package documents

import (
	"context"
	"errors"
	"fmt"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// requireBase checks the workspace has the documents base (its setting
// and its plan).
func (r *Resources) requireBase(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) error {
	if err := r.documents.RequireEnabled(ctx, in.WorkspaceID); err != nil {
		return documentError(ctx, err)
	}
	return nil
}

// viewer returns the caller, as a viewer of the documents base.
func (r *Resources) viewer(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) (docsModule.Viewer, error) {
	admin, err := in.Workspace.IsAdmin(ctx, in.Session.User)
	if err != nil {
		return docsModule.Viewer{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	return docsModule.Viewer{User: in.Session.User, Admin: admin}, nil
}

// requireFolder checks the documents base and the caller's level on a
// folder of the session workspace (null: the root, which everyone adds
// to). Returns the level. Same rules as [docsModule.Instance.AccessFolder],
// with the caller's admin flag read only when a folder needs it.
func (r *Resources) requireFolder(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	folder types.NullIDV7,
	minLevel docsModule.Level,
) (docsModule.Level, error) {
	if err := r.requireBase(ctx, in); err != nil {
		return docsModule.LevelNone, err
	}
	if !folder.Valid {
		return docsModule.LevelEdit, requireLevel(ctx, docsModule.LevelEdit, minLevel, docsModule.ErrNoSuchFolder)
	}
	level, err := r.folderLevel(ctx, in, folder.IDV7)
	if err != nil {
		return docsModule.LevelNone, err
	}
	return level, requireLevel(ctx, level, minLevel, docsModule.ErrNoSuchFolder)
}

// folderLevel returns the caller's level on a folder.
func (r *Resources) folderLevel(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	folder types.IDV7,
) (docsModule.Level, error) {
	viewer, err := r.viewer(ctx, in)
	if err != nil {
		return docsModule.LevelNone, err
	}
	levels, err := r.documents.FolderLevels(ctx, in.WorkspaceID, viewer, []types.IDV7{folder})
	if err != nil {
		return docsModule.LevelNone, fmt.Errorf("failed to resolve folder access: %w", err)
	}
	return levels[folder], nil
}

// loadDocument returns a document of the session workspace on which the
// caller has at least `minLevel`, with that level: the rules of
// [docsModule.Instance.AccessDocument], with the caller's admin flag read only once
// the document is found.
func (r *Resources) loadDocument(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	id types.IDV7,
	minLevel docsModule.Level,
) (docsModule.Document, docsModule.Level, error) {
	d, err := r.documents.Get(ctx, id)
	if err != nil {
		return docsModule.Document{}, docsModule.LevelNone, documentError(ctx, err)
	}
	if err = docsModule.RequireInWorkspace(d, in.WorkspaceID); err != nil {
		return docsModule.Document{}, docsModule.LevelNone, documentError(ctx, err)
	}
	if d.IsPage() {
		if err = r.requireBase(ctx, in); err != nil {
			return docsModule.Document{}, docsModule.LevelNone, err
		}
	}
	level, err := r.documentLevel(ctx, in, d)
	if err != nil {
		return docsModule.Document{}, docsModule.LevelNone, err
	}
	if err = requireLevel(ctx, level, minLevel, docsModule.ErrNoSuchDocument); err != nil {
		return docsModule.Document{}, docsModule.LevelNone, err
	}
	if docsModule.NeedsOpenProject(d, minLevel) {
		if err = r.requireProjectNotArchived(ctx, d.Project.IDV7); err != nil {
			return docsModule.Document{}, docsModule.LevelNone, err
		}
	}
	return d, level, nil
}

// documentLevel returns the caller's level on a document.
func (r *Resources) documentLevel(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	d docsModule.Document,
) (docsModule.Level, error) {
	levels, err := r.documentLevels(ctx, in, []docsModule.Document{d})
	if err != nil {
		return docsModule.LevelNone, err
	}
	return levels[d.ID], nil
}

// documentLevels returns the caller's level on documents.
func (r *Resources) documentLevels(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	docs []docsModule.Document,
) (map[types.IDV7]docsModule.Level, error) {
	viewer, err := r.viewer(ctx, in)
	if err != nil {
		return nil, err
	}
	levels, err := r.documents.DocumentLevels(ctx, in.WorkspaceID, viewer, docs)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve document access: %w", err)
	}
	return levels, nil
}

// requireProjectNotArchived refuses changes to the descriptions of an
// archived project.
func (r *Resources) requireProjectNotArchived(ctx context.Context, project types.IDV7) error {
	p, err := r.projects.Get(ctx, project)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return documentError(ctx, docsModule.ErrNoSuchDocument)
	}
	if err != nil {
		return fmt.Errorf("failed to get project: %w", err)
	}
	if err = projects.RequireNotArchived(p); err != nil {
		return documentError(ctx, err)
	}
	return nil
}

// requireLevel checks a level is at least `minLevel`
// ([docsModule.RequireLevel]): below view, the item is hidden (`notFound`,
// 404); otherwise the action is forbidden (403).
func requireLevel(ctx context.Context, level, minLevel docsModule.Level, notFound error) error {
	if err := docsModule.RequireLevel(level, minLevel, notFound); err != nil {
		return documentError(ctx, err)
	}
	return nil
}

// requireAllowed checks a documents feature is on in the workspace.
func (r *Resources) requireAllowed(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) error {
	if err := r.documents.Allowed(ctx, workspace, key); err != nil {
		return documentError(ctx, err)
	}
	return nil
}

// documentError maps the errors of documents to REST errors; any other
// error is wrapped as is.
func documentError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	for _, mapError := range []func(context.Context, error) error{contentError, accessError, propertiesError, collabError, commentError, historyError, navigationError,
		importError, reminderError,
	} {
		if restErr := mapError(ctx, err); restErr != nil {
			return restErr
		}
	}
	switch {
	case errors.Is(err, docsModule.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("the workspace does not have the documents base"))
	case errors.Is(err, docsModule.ErrNoSuchDocument):
		return resterrors.NewNotFound(loc.Get("document does not exist"))
	case errors.Is(err, docsModule.ErrNoSuchFolder):
		return resterrors.NewNotFound(loc.Get("folder does not exist"))
	case errors.Is(err, docsModule.ErrNoSuchVersion):
		return resterrors.NewNotFound(loc.Get("document version does not exist"))
	case errors.Is(err, docsModule.ErrInvalidDocumentName):
		restErr := resterrors.NewInvalidRequest(loc.Get("invalid name"))
		restErr.FieldError("name", loc.Get("required, at most 256 characters"))
		return restErr
	case errors.Is(err, docsModule.ErrInvalidBlock):
		return resterrors.NewInvalidRequest(loc.Get("invalid document block"))
	case errors.Is(err, docsModule.ErrUsedFolderName):
		restErr := resterrors.NewConflict(loc.Get("a folder of this name already exists here"))
		restErr.FieldError("name", loc.Get("a folder of this name already exists here"))
		return restErr
	case errors.Is(err, docsModule.ErrSystemFolder):
		return resterrors.NewConflict(loc.Get("the folders of projects and integrations cannot be changed"))
	case errors.Is(err, docsModule.ErrTooDeep):
		return resterrors.NewConflict(loc.Get("folders cannot be nested deeper"))
	case errors.Is(err, docsModule.ErrInvalidMove):
		return resterrors.NewConflict(loc.Get("a folder cannot move into itself"))
	case errors.Is(err, docsModule.ErrInvalidPosition):
		return resterrors.NewInvalidRequest(loc.Get("the siblings to place it near are not in the folder"))
	case errors.Is(err, docsModule.ErrTrashed):
		return resterrors.NewConflict(loc.Get("restore it from the trash first"))
	case errors.Is(err, docsModule.ErrHomeFolder):
		return resterrors.NewConflict(loc.Get("the page already lives in this folder"))
	case errors.Is(err, docsModule.ErrProjectLink):
		return resterrors.NewConflict(loc.Get("unlink the page from the project instead"))
	case errors.Is(err, docsModule.ErrLastOwner):
		return resterrors.NewConflict(loc.Get("a page keeps at least one owner"))
	case errors.Is(err, docsModule.ErrInvalidOwner):
		return resterrors.NewInvalidRequest(loc.Get("owners are active members of the workspace"))
	case errors.Is(err, docsModule.ErrInvalidLink):
		return resterrors.NewNotFound(loc.Get("not in the workspace"))
	case errors.Is(err, docsModule.ErrQuota):
		return resterrors.NewPlanQuota()
	case errors.Is(err, projects.ErrProjectArchived):
		return resterrors.NewProjectArchived(loc.Get("unarchive the project to change it"))
	default:
		return err
	}
}

// contentError maps the content errors, as an error.
func contentError(ctx context.Context, err error) error {
	if restErr := ContentError(ctx, err); restErr != nil {
		return restErr
	}
	return nil
}

// accessError maps the access errors (a level too low, invalid access
// entries) to REST errors, or returns nil.
func accessError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrNoIntegrationFolder):
		return resterrors.NewNotFound(loc.Get("this integration has no folder"))
	case errors.Is(err, docsModule.ErrForbidden):
		return resterrors.NewForbidden(loc.Get("your access to it does not allow this"))
	case errors.Is(err, docsModule.ErrTooManyEntries):
		restErr := resterrors.NewInvalidRequest(loc.Get("too many access entries"))
		restErr.FieldError("entries", loc.Get("at most 100 entries"))
		return restErr
	case errors.Is(err, docsModule.ErrInvalidEntry):
		restErr := resterrors.NewInvalidRequest(loc.Get("invalid access entry"))
		restErr.FieldError(
			"entries",
			loc.Get("each principal once, with an id exactly for users, groups, projects and chats"),
		)
		return restErr
	case errors.Is(err, docsModule.ErrInvalidPrincipal):
		restErr := resterrors.NewInvalidRequest(loc.Get("invalid access entry"))
		restErr.FieldError("entries", loc.Get("users, groups, projects and chats are of the workspace"))
		return restErr
	default:
		return nil
	}
}
