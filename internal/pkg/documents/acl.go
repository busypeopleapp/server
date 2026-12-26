package documents

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// MaxAccessEntries is how many entries users set on a folder or a page.
const MaxAccessEntries = 100

var (
	// ErrInvalidEntry is returned for an access entry whose principal or
	// level is invalid, or given twice.
	ErrInvalidEntry = errors.New("invalid access entry")
	// ErrInvalidPrincipal is returned for an access entry whose user,
	// group, project or chat is not in the workspace.
	ErrInvalidPrincipal = errors.New("principal not in the workspace")
	// ErrTooManyEntries is returned when setting more than
	// [MaxAccessEntries] entries.
	ErrTooManyEntries = errors.New("too many access entries")
)

// Principal is who an access entry is for.
type Principal string

const (
	// PrincipalUser is a member of the workspace.
	PrincipalUser Principal = "user"
	// PrincipalGroup is the members of a workspace group.
	PrincipalGroup Principal = "group"
	// PrincipalProjectMembers is the members of a project.
	PrincipalProjectMembers Principal = "project_members"
	// PrincipalProjectAdmins is the admins of a project.
	PrincipalProjectAdmins Principal = "project_admins"
	// PrincipalChatParticipants is the participants of a chat.
	PrincipalChatParticipants Principal = "chat_participants"
	// PrincipalWorkspaceMembers is every member of the workspace.
	PrincipalWorkspaceMembers Principal = "workspace_members"
	// PrincipalWorkspaceAdmins is the workspace admins.
	PrincipalWorkspaceAdmins Principal = "workspace_admins"
)

// EntrySource tells where an access entry comes from.
type EntrySource string

const (
	// SourceDirect entries are set by users.
	SourceDirect EntrySource = "direct"
	// SourceSystem entries come with a project's or an integration's
	// folder; they stay.
	SourceSystem EntrySource = "system"
	// SourceProjectLink entries come with a link to a project, and go
	// with it.
	SourceProjectLink EntrySource = "project_link"
)

// NewEntry is an access entry to set: `ID` is the user, group, project or
// chat of the principal, null for the workspace's members or admins.
type NewEntry struct {
	Principal Principal
	ID        types.NullIDV7
	Level     Level
}

// Entry is an access entry of a folder or a page.
type Entry struct {
	NewEntry

	EntryID types.IDV7
	Source  EntrySource
	// Folder is the folder an inherited entry is set on.
	Folder    types.NullIDV7
	CreatedAt time.Time
}

// AccessList is the access of a folder or a page: its own entries, and
// those it inherits from its folders, nearest first, unless restricted.
type AccessList struct {
	Restricted bool
	Entries    []Entry
	Inherited  []Entry
}

// DocumentAccess returns the access list of a page.
func (i *Instance) DocumentAccess(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (AccessList, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	d, err := i.page(ctx, q, workspace, id)
	if err != nil {
		return AccessList{}, err
	}
	own, err := i.entries(ctx, q, types.NewNullIDV7FromIDV7(&id), types.NullIDV7{})
	if err != nil {
		return AccessList{}, err
	}
	out := AccessList{Restricted: d.Restricted, Entries: own}
	if !d.Restricted && d.Folder.Valid {
		if out.Inherited, err = i.inheritedEntries(ctx, q, d.Folder.IDV7); err != nil {
			return AccessList{}, err
		}
	}
	return out, nil
}

// FolderAccess returns the access list of a folder.
func (i *Instance) FolderAccess(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (AccessList, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	f, err := i.GetFolder(ctx, workspace, id, tx...)
	if err != nil {
		return AccessList{}, err
	}
	own, err := i.entries(ctx, q, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&id))
	if err != nil {
		return AccessList{}, err
	}
	out := AccessList{Restricted: f.Restricted, Entries: own}
	if !f.Restricted && f.Parent.Valid {
		if out.Inherited, err = i.inheritedEntries(ctx, q, f.Parent.IDV7); err != nil {
			return AccessList{}, err
		}
	}
	return out, nil
}

// SetDocumentAccess replaces the entries users set on a page, and whether
// it is restricted. System and project link entries stay.
func (i *Instance) SetDocumentAccess(
	ctx context.Context,
	workspace, id types.IDV7,
	restricted bool,
	entries []NewEntry,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	if err := i.validEntries(ctx, workspace, entries, tx...); err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	d, err := i.changeablePage(ctx, q, workspace, id)
	if err != nil {
		return err
	}
	target := types.NewNullIDV7FromIDV7(&id)
	if err = i.replaceEntries(ctx, q, workspace, target, types.NullIDV7{}, entries, actor); err != nil {
		return err
	}
	if err = q.SetDocumentRestricted(
		ctx,
		&repository.SetDocumentRestrictedParams{ID: id, Restricted: restricted},
	); err != nil {
		i.logger.Warn("failed to set the page restricted", zap.Error(err))
		return db.Error(err)
	}
	if err = i.live(ctx, tx[0], workspace, EventAccessChanged, documentEvent(id, d.Folder)); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// SetFolderAccess replaces the entries users set on a folder, and whether
// it is restricted. `/projects` and `/integrations` cannot change, and a
// project's or an integration's folder stays restricted, keeping its system
// entries.
func (i *Instance) SetFolderAccess(
	ctx context.Context,
	workspace, id types.IDV7,
	restricted bool,
	entries []NewEntry,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	if err := i.validEntries(ctx, workspace, entries, tx...); err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	target := types.NewNullIDV7FromIDV7(&id)
	f, err := i.writableFolder(ctx, q, workspace, target)
	if err != nil {
		return err
	}
	if f.System.holdsSystem() || (f.System != "" && !restricted) {
		return ErrSystemFolder
	}
	if err = i.replaceEntries(ctx, q, workspace, types.NullIDV7{}, target, entries, actor); err != nil {
		return err
	}
	if err = q.SetFolderRestricted(
		ctx,
		&repository.SetFolderRestrictedParams{ID: id, Restricted: restricted},
	); err != nil {
		i.logger.Warn("failed to set the folder restricted", zap.Error(err))
		return db.Error(err)
	}
	if err = i.live(ctx, tx[0], workspace, EventAccessChanged, folderEvent(id, f.Parent)); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// entries returns the entries of a page or a folder.
func (i *Instance) entries(
	ctx context.Context,
	q repository.TXQuerier,
	document, folder types.NullIDV7,
) ([]Entry, error) {
	rows, err := q.SelectAccessEntries(
		ctx,
		&repository.SelectAccessEntriesParams{Document: document, Folder: folder},
	)
	if err != nil {
		i.logger.Warn("failed to read access entries", zap.Error(err))
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, entryFromDB), nil
}

// inheritedEntries returns the entries of a folder and of its ancestors
// up to a restricted one, nearest first, with the folder they are on.
func (i *Instance) inheritedEntries(
	ctx context.Context,
	q repository.TXQuerier,
	folder types.IDV7,
) ([]Entry, error) {
	ancestors, err := q.SelectFolderAncestors(ctx, folder)
	if err != nil {
		i.logger.Warn("failed to read folder ancestors", zap.Error(err))
		return nil, db.Error(err)
	}
	var out []Entry
	for _, f := range ancestors {
		own, errEntries := i.entries(ctx, q, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&f.ID))
		if errEntries != nil {
			return nil, errEntries
		}
		out = append(out, own...)
		if f.Restricted {
			break
		}
	}
	return out, nil
}

// validEntries checks entries to set: at most [MaxAccessEntries], each
// principal valid, once, and in the workspace.
func (i *Instance) validEntries(ctx context.Context, workspace types.IDV7, entries []NewEntry, tx ...pgx.Tx) error {
	if len(entries) > MaxAccessEntries {
		return ErrTooManyEntries
	}
	type key struct {
		principal Principal
		id        types.NullIDV7
	}
	seen := make(map[key]struct{}, len(entries))
	byKind := make(map[Principal][]types.IDV7)
	for _, e := range entries {
		if e.Level < LevelView || e.Level > LevelManage || !validPrincipal(e) {
			return ErrInvalidEntry
		}
		k := key{e.Principal, e.ID}
		if _, dup := seen[k]; dup {
			return ErrInvalidEntry
		}
		seen[k] = struct{}{}
		if e.ID.Valid {
			kind := e.Principal
			if kind == PrincipalProjectAdmins {
				kind = PrincipalProjectMembers
			}
			byKind[kind] = append(byKind[kind], e.ID.IDV7)
		}
	}
	return i.principalsInWorkspace(ctx, workspace, byKind, tx...)
}

// principalsInWorkspace checks the users, groups, projects and chats are
// in the workspace.
func (i *Instance) principalsInWorkspace(
	ctx context.Context,
	workspace types.IDV7,
	byKind map[Principal][]types.IDV7,
	tx ...pgx.Tx,
) error {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	for kind, ids := range byKind {
		slices.SortFunc(ids, func(a, b types.IDV7) int { return strings.Compare(a.String(), b.String()) })
		ids = slices.Compact(ids)
		var found []types.IDV7
		var err error
		switch kind {
		case PrincipalUser:
			for _, user := range ids {
				member, errMember := i.workspaces.IsMember(ctx, workspace, user, tx...)
				if errMember != nil {
					return errMember
				}
				if !member {
					return ErrInvalidPrincipal
				}
			}
			continue
		case PrincipalGroup:
			found, err = q.SelectWorkspaceGroupsAmong(
				ctx,
				&repository.SelectWorkspaceGroupsAmongParams{Workspace: workspace, Ids: ids},
			)
		case PrincipalChatParticipants:
			found, err = q.SelectWorkspaceChatsAmong(
				ctx,
				&repository.SelectWorkspaceChatsAmongParams{Workspace: workspace, Ids: ids},
			)
		case PrincipalProjectMembers, PrincipalProjectAdmins:
			found, err = q.SelectWorkspaceProjectsAmong(
				ctx,
				&repository.SelectWorkspaceProjectsAmongParams{Workspace: workspace, Ids: ids},
			)
		case PrincipalWorkspaceMembers, PrincipalWorkspaceAdmins:
			// They have no id.
			continue
		}
		if err != nil {
			i.logger.Warn("failed to check principals", zap.Error(err))
			return db.Error(err)
		}
		if len(found) != len(ids) {
			return ErrInvalidPrincipal
		}
	}
	return nil
}

// replaceEntries replaces the direct entries of a page or a folder.
func (i *Instance) replaceEntries(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	document, folder types.NullIDV7,
	entries []NewEntry,
	actor *types.IDV7,
) error {
	if err := q.DeleteDirectAccessEntries(
		ctx,
		&repository.DeleteDirectAccessEntriesParams{Document: document, Folder: folder},
	); err != nil {
		i.logger.Warn("failed to drop access entries", zap.Error(err))
		return db.Error(err)
	}
	for _, e := range entries {
		if err := i.insertEntry(ctx, q, workspace, document, folder, e, SourceDirect, actor); err != nil {
			return err
		}
	}
	return nil
}

// insertEntry adds an access entry to a page or a folder.
func (i *Instance) insertEntry(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	document, folder types.NullIDV7,
	e NewEntry,
	source EntrySource,
	actor *types.IDV7,
) error {
	params := &repository.InsertAccessEntryParams{
		Workspace: workspace,
		Document:  document,
		Folder:    folder,
		Principal: repository.DocumentsPrincipal(e.Principal),
		Level:     repository.DocumentsAccessLevel(e.Level.String()),
		Source:    repository.DocumentsAclSource(source),
		CreatedBy: types.NewNullIDV7FromIDV7(actor),
	}
	switch e.Principal {
	case PrincipalUser:
		params.PrincipalUser = e.ID
	case PrincipalGroup:
		params.PrincipalGroup = e.ID
	case PrincipalProjectMembers, PrincipalProjectAdmins:
		params.PrincipalProject = e.ID
	case PrincipalChatParticipants:
		params.PrincipalChat = e.ID
	case PrincipalWorkspaceMembers, PrincipalWorkspaceAdmins:
	}
	if err := q.InsertAccessEntry(ctx, params); err != nil {
		i.logger.Warn("failed to add access entry", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// insertRootEntries gives a new folder or page at the root its default
// access: the workspace members view it.
func (i *Instance) insertRootEntries(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	document, folder types.NullIDV7,
	actor *types.IDV7,
) error {
	return i.insertEntry(ctx, q, workspace, document, folder,
		NewEntry{Principal: PrincipalWorkspaceMembers, Level: LevelView}, SourceDirect, actor)
}

// insertProjectLinkEntry lets the members of a project view a page linked
// to it.
func (i *Instance) insertProjectLinkEntry(
	ctx context.Context,
	q repository.TXQuerier,
	d Document,
	project types.IDV7,
	actor *types.IDV7,
) error {
	return i.insertEntry(ctx, q, d.Workspace, types.NewNullIDV7FromIDV7(&d.ID), types.NullIDV7{},
		NewEntry{
			Principal: PrincipalProjectMembers,
			ID:        types.NewNullIDV7FromIDV7(&project),
			Level:     LevelView,
		}, SourceProjectLink, actor)
}

// insertProjectFolderEntries gives a project's folder its system access:
// the project's members edit it, its admins manage it.
func (i *Instance) insertProjectFolderEntries(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, folder, project types.IDV7,
) error {
	target := types.NewNullIDV7FromIDV7(&folder)
	id := types.NewNullIDV7FromIDV7(&project)
	for _, e := range []NewEntry{
		{Principal: PrincipalProjectMembers, ID: id, Level: LevelEdit},
		{Principal: PrincipalProjectAdmins, ID: id, Level: LevelManage},
	} {
		if err := i.insertEntry(ctx, q, workspace, types.NullIDV7{}, target, e, SourceSystem, nil); err != nil {
			return err
		}
	}
	return nil
}

// validPrincipal reports whether an entry has an id exactly when its
// principal needs one.
func validPrincipal(e NewEntry) bool {
	switch e.Principal {
	case PrincipalUser, PrincipalGroup, PrincipalProjectMembers, PrincipalProjectAdmins, PrincipalChatParticipants:
		return e.ID.Valid
	case PrincipalWorkspaceMembers, PrincipalWorkspaceAdmins:
		return !e.ID.Valid
	default:
		return false
	}
}

// entryFromDB maps an access entry row.
func entryFromDB(r *repository.DocumentsAcl) Entry {
	level, _ := ParseLevel(string(r.Level))
	e := Entry{
		Principal: Principal(r.Principal),
		Level:     level,
		EntryID:   r.ID,
		Source:    EntrySource(r.Source),
		Folder:    r.Folder,
		CreatedAt: r.CreatedAt,
	}
	switch {
	case r.PrincipalUser.Valid:
		e.ID = r.PrincipalUser
	case r.PrincipalGroup.Valid:
		e.ID = r.PrincipalGroup
	case r.PrincipalProject.Valid:
		e.ID = r.PrincipalProject
	case r.PrincipalChat.Valid:
		e.ID = r.PrincipalChat
	}
	return e
}
