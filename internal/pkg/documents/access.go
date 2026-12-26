package documents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidLevel is returned for an unknown access level.
var ErrInvalidLevel = errors.New("invalid access level")

// Level is an access level to a folder or a page. Levels are ordered: each
// one includes those before it.
type Level int

const (
	// LevelNone gives no access: the item is hidden.
	LevelNone Level = iota
	// LevelView reads.
	LevelView
	// LevelComment reads and comments.
	LevelComment
	// LevelEdit changes the content and the name, and adds things to a
	// folder.
	LevelEdit
	// LevelManage also moves, trashes, restores and shares.
	LevelManage
)

// levelComment and levelNone are the names of [LevelComment] and
// [LevelNone].
const (
	levelComment = "comment"
	levelNone    = "none"
)

// String returns the level's name, as stored and in the API.
func (l Level) String() string {
	switch l {
	case LevelView:
		return "view"
	case LevelComment:
		return levelComment
	case LevelEdit:
		return "edit"
	case LevelManage:
		return "manage"
	case LevelNone:
		return levelNone
	default:
		return levelNone
	}
}

// ParseLevel returns the level of a name, but `none`.
func ParseLevel(s string) (Level, error) {
	switch s {
	case "view":
		return LevelView, nil
	case levelComment:
		return LevelComment, nil
	case "edit":
		return LevelEdit, nil
	case "manage":
		return LevelManage, nil
	default:
		return LevelNone, ErrInvalidLevel
	}
}

// Viewer is who accesses the documents base of a workspace.
type Viewer struct {
	User types.IDV7
	// Admin is set for a workspace admin, who manages everything.
	Admin bool
}

// access resolves the levels of a viewer in a workspace. It loads what it
// needs once: make one per request, not to be shared between goroutines.
//
// A workspace admin manages everything; so do the owners of a page.
// Otherwise a folder or a page gets the highest level among its entries
// that match the viewer and, unless it is restricted, its parent folder's
// level (a page's home folder). `/projects` is viewed by the members of any
// project, `/integrations` by the workspace admins only. Descriptions follow their project: its members edit them, and
// every member views those of a project that is not private.
type access struct {
	i         *Instance
	workspace types.IDV7
	viewer    Viewer
	// tx, when set, is the transaction the resolution reads in (to see a
	// document it creates).
	tx []pgx.Tx

	loaded        bool
	groups        map[types.IDV7]struct{}
	projects      map[types.IDV7]bool // projects maps the viewer's projects to whether it is an admin.
	chats         map[types.IDV7]struct{}
	folders       map[types.IDV7]*repository.SelectWorkspaceFoldersAccessRow
	folderEntries map[types.IDV7][]*repository.DocumentsAcl
	folderLevels  map[types.IDV7]Level
}

// FolderLevels returns a viewer's level on folders of a workspace; an
// unknown folder gives none.
func (i *Instance) FolderLevels(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
	folders []types.IDV7,
) (map[types.IDV7]Level, error) {
	a := i.newAccess(workspace, viewer)
	out := make(map[types.IDV7]Level, len(folders))
	for _, id := range folders {
		level, err := a.folderOrRootLevel(ctx, types.NewNullIDV7FromIDV7(&id))
		if err != nil {
			return nil, err
		}
		out[id] = level
	}
	return out, nil
}

// DocumentLevels returns a viewer's level on documents of a workspace.
func (i *Instance) DocumentLevels(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
	docs []Document,
) (map[types.IDV7]Level, error) {
	return i.newAccess(workspace, viewer).documentLevels(ctx, docs)
}

// newAccess returns the access resolver of a viewer in a workspace.
func (i *Instance) newAccess(workspace types.IDV7, viewer Viewer) *access {
	return &access{i: i, workspace: workspace, viewer: viewer}
}

// folderOrRootLevel returns the viewer's level on a folder; the root (null)
// takes pages and folders from everyone (edit), and an unknown folder
// gives none.
func (a *access) folderOrRootLevel(ctx context.Context, folder types.NullIDV7) (Level, error) {
	if !folder.Valid {
		return LevelEdit, nil
	}
	if a.viewer.Admin {
		return LevelManage, nil
	}
	if err := a.load(ctx); err != nil {
		return LevelNone, err
	}
	return a.folderLevel(folder.IDV7, 0), nil
}

// documentLevels returns the viewer's level on each document.
func (a *access) documentLevels(ctx context.Context, docs []Document) (map[types.IDV7]Level, error) {
	out := make(map[types.IDV7]Level, len(docs))
	if a.viewer.Admin {
		for _, d := range docs {
			out[d.ID] = LevelManage
		}
		return out, nil
	}
	if err := a.load(ctx); err != nil {
		return nil, err
	}
	pages := make([]types.IDV7, 0, len(docs))
	for _, d := range docs {
		if d.IsPage() {
			pages = append(pages, d.ID)
		}
	}
	owned, entries, err := a.pagesAccess(ctx, pages)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if !d.IsPage() {
			if out[d.ID], err = a.descriptionLevel(ctx, d); err != nil {
				return nil, err
			}
			continue
		}
		if _, ok := owned[d.ID]; ok {
			out[d.ID] = LevelManage
			continue
		}
		level := a.entriesLevel(entries[d.ID])
		if !d.Restricted && d.Folder.Valid {
			level = max(level, a.folderLevel(d.Folder.IDV7, 0))
		}
		out[d.ID] = level
	}
	return out, nil
}

// listFilter fills the visibility filter of the page listing.
func (a *access) listFilter(ctx context.Context, params *repository.SelectDocumentsParams) error {
	if a.viewer.Admin {
		params.AllVisible = true
		return nil
	}
	if err := a.load(ctx); err != nil {
		return err
	}
	params.Viewer = a.viewer.User
	for id := range a.folders {
		if a.folderLevel(id, 0) >= LevelView {
			params.VisibleFolders = append(params.VisibleFolders, id)
		}
	}
	p := a.principals()
	params.ViewerGroups, params.ViewerProjects, params.ViewerAdminProjects, params.ViewerChats =
		p.groups, p.projects, p.adminProjects, p.chats
	return nil
}

// viewerPrincipals are the groups, projects and chats of a viewer, as
// query arguments.
type viewerPrincipals struct {
	groups, projects, adminProjects, chats []types.IDV7
}

// principals returns the loaded principals of the viewer.
func (a *access) principals() viewerPrincipals {
	var p viewerPrincipals
	for id := range a.groups {
		p.groups = append(p.groups, id)
	}
	for id, admin := range a.projects {
		p.projects = append(p.projects, id)
		if admin {
			p.adminProjects = append(p.adminProjects, id)
		}
	}
	for id := range a.chats {
		p.chats = append(p.chats, id)
	}
	return p
}

// load reads the viewer's principals and the folders of the workspace,
// with their entries.
func (a *access) load(ctx context.Context) error {
	if a.loaded {
		return nil
	}
	q := repository.QWithOptionalTX(a.i.db.Read().GetRepository(), a.tx...)
	groups, err := q.SelectViewerGroups(
		ctx,
		&repository.SelectViewerGroupsParams{Workspace: a.workspace, Viewer: a.viewer.User},
	)
	if err != nil {
		a.i.logger.Warn("failed to read the viewer's groups", zap.Error(err))
		return db.Error(err)
	}
	projectRows, err := q.SelectViewerProjects(
		ctx,
		&repository.SelectViewerProjectsParams{Workspace: a.workspace, Viewer: a.viewer.User},
	)
	if err != nil {
		a.i.logger.Warn("failed to read the viewer's projects", zap.Error(err))
		return db.Error(err)
	}
	chats, err := q.SelectViewerChats(
		ctx,
		&repository.SelectViewerChatsParams{Workspace: a.workspace, Viewer: a.viewer.User},
	)
	if err != nil {
		a.i.logger.Warn("failed to read the viewer's chats", zap.Error(err))
		return db.Error(err)
	}
	folders, err := q.SelectWorkspaceFoldersAccess(ctx, a.workspace)
	if err != nil {
		a.i.logger.Warn("failed to read the workspace folders", zap.Error(err))
		return db.Error(err)
	}
	entries, err := q.SelectWorkspaceFolderAccessEntries(ctx, a.workspace)
	if err != nil {
		a.i.logger.Warn("failed to read the folders access", zap.Error(err))
		return db.Error(err)
	}

	a.groups = toSet(groups)
	a.chats = toSet(chats)
	a.projects = make(map[types.IDV7]bool, len(projectRows))
	for _, r := range projectRows {
		a.projects[r.Project] = r.IsAdmin
	}
	a.folders = make(map[types.IDV7]*repository.SelectWorkspaceFoldersAccessRow, len(folders))
	for _, f := range folders {
		a.folders[f.ID] = f
	}
	a.folderEntries = make(map[types.IDV7][]*repository.DocumentsAcl)
	for _, e := range entries {
		a.folderEntries[e.Folder.IDV7] = append(a.folderEntries[e.Folder.IDV7], e)
	}
	a.folderLevels = make(map[types.IDV7]Level, len(folders))
	a.loaded = true
	return nil
}

// folderLevel returns the viewer's level on a loaded folder, remembered.
// `depth` stops a corrupted (cyclic) tree.
func (a *access) folderLevel(id types.IDV7, depth int) Level {
	if level, ok := a.folderLevels[id]; ok {
		return level
	}
	f, ok := a.folders[id]
	if !ok || depth > MaxFolderDepth {
		return LevelNone
	}
	var level Level
	if f.System.Valid && f.System.DocumentsFolderSystem == repository.DocumentsFolderSystemProjects {
		if len(a.projects) > 0 {
			level = LevelView
		}
	} else {
		level = a.entriesLevel(a.folderEntries[id])
		if !f.Restricted && f.Parent.Valid {
			level = max(level, a.folderLevel(f.Parent.IDV7, depth+1))
		}
	}
	a.folderLevels[id] = level
	return level
}

// entriesLevel returns the highest level among the entries matching the
// viewer.
func (a *access) entriesLevel(entries []*repository.DocumentsAcl) Level {
	level := LevelNone
	for _, e := range entries {
		if a.matches(e) {
			if l, err := ParseLevel(string(e.Level)); err == nil {
				level = max(level, l)
			}
		}
	}
	return level
}

// matches reports whether an entry's principal includes the viewer.
func (a *access) matches(e *repository.DocumentsAcl) bool {
	switch e.Principal {
	case repository.DocumentsPrincipalWorkspaceMembers:
		return true
	case repository.DocumentsPrincipalWorkspaceAdmins:
		return a.viewer.Admin
	case repository.DocumentsPrincipalUser:
		return e.PrincipalUser.Valid && e.PrincipalUser.IDV7 == a.viewer.User
	case repository.DocumentsPrincipalGroup:
		_, ok := a.groups[e.PrincipalGroup.IDV7]
		return e.PrincipalGroup.Valid && ok
	case repository.DocumentsPrincipalProjectMembers:
		_, ok := a.projects[e.PrincipalProject.IDV7]
		return e.PrincipalProject.Valid && ok
	case repository.DocumentsPrincipalProjectAdmins:
		return e.PrincipalProject.Valid && a.projects[e.PrincipalProject.IDV7]
	case repository.DocumentsPrincipalChatParticipants:
		_, ok := a.chats[e.PrincipalChat.IDV7]
		return e.PrincipalChat.Valid && ok
	default:
		return false
	}
}

// pagesAccess returns which of the pages the viewer owns, and their
// entries.
func (a *access) pagesAccess(
	ctx context.Context,
	pages []types.IDV7,
) (map[types.IDV7]struct{}, map[types.IDV7][]*repository.DocumentsAcl, error) {
	if len(pages) == 0 {
		return nil, nil, nil
	}
	q := repository.QWithOptionalTX(a.i.db.Read().GetRepository(), a.tx...)
	owned, err := q.SelectOwnedDocuments(
		ctx,
		&repository.SelectOwnedDocumentsParams{Owner: a.viewer.User, Documents: pages},
	)
	if err != nil {
		a.i.logger.Warn("failed to read the viewer's pages", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	rows, err := q.SelectDocumentsAccessEntries(ctx, pages)
	if err != nil {
		a.i.logger.Warn("failed to read the pages access", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	entries := make(map[types.IDV7][]*repository.DocumentsAcl, len(pages))
	for _, e := range rows {
		entries[e.Document.IDV7] = append(entries[e.Document.IDV7], e)
	}
	return toSet(owned), entries, nil
}

// descriptionLevel returns the viewer's level on a task or milestone
// description, or a comment's body.
func (a *access) descriptionLevel(ctx context.Context, d Document) (Level, error) {
	if d.Profile == ProfileComment {
		return a.commentLevel(ctx, d)
	}
	if !d.Project.Valid {
		return LevelNone, nil
	}
	if _, member := a.projects[d.Project.IDV7]; member {
		return LevelEdit, nil
	}
	p, err := a.i.projects.Get(ctx, d.Project.IDV7)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return LevelNone, nil
	}
	if err != nil {
		return LevelNone, fmt.Errorf("failed to get project: %w", err)
	}
	if p.Private() {
		return LevelNone, nil
	}
	return LevelView, nil
}

// toSet returns the ids as a set.
func toSet(ids []types.IDV7) map[types.IDV7]struct{} {
	out := make(map[types.IDV7]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

// commentLevel returns the viewer's level on a comment's body: the one on
// its page, or, for a task comment, the view level for those who see the
// task (its comments change through their own methods only).
func (a *access) commentLevel(ctx context.Context, d Document) (Level, error) {
	q := repository.QWithOptionalTX(a.i.db.Read().GetRepository(), a.tx...)
	target, err := q.SelectCommentTarget(ctx, d.ID)
	if db.IsErrNotFound(err) {
		return LevelNone, nil
	}
	if err != nil {
		a.i.logger.Warn("failed to read a comment's page", zap.Error(err))
		return LevelNone, db.Error(err)
	}
	if target.Task.Valid {
		return a.taskCommentLevel(ctx, target.Task.IDV7)
	}
	row, err := q.SelectDocumentByID(ctx, target.Document.IDV7)
	if err != nil {
		a.i.logger.Warn("failed to read a comment's page", zap.Error(err))
		return LevelNone, db.Error(err)
	}
	levels, err := a.documentLevels(ctx, []Document{documentFromDB(row)})
	if err != nil {
		return LevelNone, err
	}
	return levels[target.Document.IDV7], nil
}

// taskCommentLevel returns the viewer's level on the body of a task's
// comment: view for those who see the task's project.
func (a *access) taskCommentLevel(ctx context.Context, task types.IDV7) (Level, error) {
	t, err := a.i.projects.GetTask(ctx, task, a.tx...)
	if errors.Is(err, projects.ErrNoSuchTask) {
		return LevelNone, nil
	}
	if err != nil {
		return LevelNone, fmt.Errorf("failed to get task: %w", err)
	}
	if _, member := a.projects[t.Project]; member || a.viewer.Admin {
		return LevelView, nil
	}
	p, err := a.i.projects.Get(ctx, t.Project, a.tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return LevelNone, nil
	}
	if err != nil {
		return LevelNone, fmt.Errorf("failed to get project: %w", err)
	}
	if p.Private() {
		return LevelNone, nil
	}
	return LevelView, nil
}
