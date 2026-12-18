package projects

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// Project group errors. A group the actor may not see is reported as
// missing ([ErrNoSuchGroup]), as a hidden private project is.
var (
	// ErrNoSuchGroup is returned when a project group does not exist, or
	// is a private group the actor may not see.
	ErrNoSuchGroup = errors.New("no such project group")
	// ErrNotGroupAdmin is returned when a change needs an admin of the
	// group or of its workspace.
	ErrNotGroupAdmin = errors.New("not a project group admin nor a workspace admin")
)

// GroupRole is the role of a user in a project group.
type GroupRole string

const (
	// GroupRoleAdmin is an admin of the group.
	GroupRoleAdmin GroupRole = "admin"
	// GroupRoleMember is a member of the group who is not its admin.
	GroupRoleMember GroupRole = "member"
	// GroupRoleNone is a user outside the group.
	GroupRoleNone GroupRole = "none"
)

// ProjectGroup is a group of projects of a workspace, with its own members
// and admins (see README.md, "Project groups").
type ProjectGroup struct {
	ID          types.IDV7
	Workspace   types.IDV7
	Name        string
	Slug        string
	Description string
	LucideIcon  string
	// Private hides the group from users who are neither its members nor
	// workspace admins.
	Private   bool
	CreatedAt time.Time
	UpdatedAt time.Time
	// MembersCount counts its members, admins included; AdminsCount its
	// admins.
	MembersCount int64
	AdminsCount  int64
	// ProjectsCount counts the projects of the group the actor who read it
	// sees.
	ProjectsCount int64
	// MyRole is the role in the group of the actor who read it, and
	// CanManage whether they may change it ([Instance.CanManageGroup]).
	MyRole    GroupRole
	CanManage bool
}

// GroupRef names a project's group as a reader sees it. A private group
// the reader is neither a member of nor a workspace admin is not
// Visible: only its ID and Name are then given.
type GroupRef struct {
	ID         types.IDV7
	Name       string
	Slug       string
	LucideIcon string
	Visible    bool
}

// GroupRefs returns the groups of `ids` as `actor` sees them, by ID; a
// missing group is left out.
func (i *Instance) GroupRefs(
	ctx context.Context,
	ids []types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) (map[types.IDV7]GroupRef, error) {
	refs := make(map[types.IDV7]GroupRef, len(ids))
	if len(ids) == 0 {
		return refs, nil
	}
	wsAdmin, err := actor.workspaceAdmin(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectGroupRefs(ctx, &repository.SelectProjectGroupRefsParams{Ids: ids, Caller: actor.User})
	if err != nil {
		i.logger.Warn("failed to read project groups", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, r := range rows {
		ref := GroupRef{ID: r.ID, Name: r.Name, Visible: !r.Private || wsAdmin || r.CallerMember}
		if ref.Visible {
			ref.Slug, ref.LucideIcon = r.Slug, db.ToString(r.LucideIcon)
		}
		refs[r.ID] = ref
	}
	return refs, nil
}

// GetGroup returns a project group as `actor` sees it: [ErrNoSuchGroup]
// when it does not exist, or is private and the actor is neither its
// member nor a workspace admin.
func (i *Instance) GetGroup(ctx context.Context, id types.IDV7, actor Actor, tx ...pgx.Tx) (ProjectGroup, error) {
	wsAdmin, err := actor.workspaceAdmin(ctx)
	if err != nil {
		return ProjectGroup{}, err
	}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectProjectGroup(ctx, &repository.SelectProjectGroupParams{
		ID: id, Caller: actor.User, CallerIsWsAdmin: wsAdmin,
	})
	if db.IsErrNotFound(err) {
		return ProjectGroup{}, ErrNoSuchGroup
	}
	if err != nil {
		i.logger.Warn("failed to read project group", zap.Error(err))
		return ProjectGroup{}, db.Error(err)
	}
	g := groupFromDB(&row.ProjectsGroup, row.MembersCount, row.AdminsCount, row.ProjectsCount)
	g.setRole(GroupRole(row.CallerRole), wsAdmin)
	if g.Private && !wsAdmin && g.MyRole == GroupRoleNone {
		return ProjectGroup{}, ErrNoSuchGroup
	}
	return g, nil
}

// GetGroupBySlug returns the project group of `workspace` with this slug,
// as [Instance.GetGroup] does.
func (i *Instance) GetGroupBySlug(
	ctx context.Context,
	workspace types.IDV7,
	slug string,
	actor Actor,
	tx ...pgx.Tx,
) (ProjectGroup, error) {
	id, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectGroupIDBySlug(ctx, &repository.SelectProjectGroupIDBySlugParams{Workspace: workspace, Slug: slug})
	if db.IsErrNotFound(err) {
		return ProjectGroup{}, ErrNoSuchGroup
	}
	if err != nil {
		i.logger.Warn("failed to resolve project group slug", zap.Error(err))
		return ProjectGroup{}, db.Error(err)
	}
	return i.GetGroup(ctx, id, actor, tx...)
}

// ListGroups lists the project groups of `workspace` that `actor` sees,
// by name, with the total for pagination.
func (i *Instance) ListGroups(
	ctx context.Context,
	workspace types.IDV7,
	actor Actor,
	limit, offset int32,
	tx ...pgx.Tx,
) ([]ProjectGroup, int64, error) {
	wsAdmin, err := actor.workspaceAdmin(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectGroups(ctx, &repository.SelectProjectGroupsParams{
			Workspace: workspace, Caller: actor.User, CallerIsWsAdmin: wsAdmin, Lim: limit, Off: offset,
		})
	if err != nil {
		i.logger.Warn("failed to list project groups", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectProjectGroupsRow) ProjectGroup {
		g := groupFromDB(&r.ProjectsGroup, r.MembersCount, r.AdminsCount, r.ProjectsCount)
		g.setRole(GroupRole(r.CallerRole), wsAdmin)
		return g
	}), total, nil
}

// GroupRole returns the role of `user` in the group: [GroupRoleNone] when
// they are not one of its members, whether they administer the workspace
// or not.
func (i *Instance) GroupRole(ctx context.Context, group, user types.IDV7, tx ...pgx.Tx) (GroupRole, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectGroupMember(ctx, &repository.SelectProjectGroupMemberParams{GroupID: group, UserID: user})
	if db.IsErrNotFound(err) {
		return GroupRoleNone, nil
	}
	if err != nil {
		i.logger.Warn("failed to read project group membership", zap.Error(err))
		return GroupRoleNone, db.Error(err)
	}
	if row.IsAdmin {
		return GroupRoleAdmin, nil
	}
	return GroupRoleMember, nil
}

// CanManageGroup reports whether `actor` may change the group, its members
// and its labels: an admin of the group or of its workspace.
func (i *Instance) CanManageGroup(ctx context.Context, group types.IDV7, actor Actor, tx ...pgx.Tx) (bool, error) {
	ok, err := actor.workspaceAdmin(ctx)
	if err != nil || ok {
		return ok, err
	}
	role, err := i.GroupRole(ctx, group, actor.User, tx...)
	if err != nil {
		return false, fmt.Errorf("failed to check project group admin: %w", err)
	}
	return role == GroupRoleAdmin, nil
}

// RequireGroupAdmin checks `actor` may manage the group
// ([Instance.CanManageGroup]), else [ErrNotGroupAdmin].
func (i *Instance) RequireGroupAdmin(ctx context.Context, group types.IDV7, actor Actor, tx ...pgx.Tx) error {
	ok, err := i.CanManageGroup(ctx, group, actor, tx...)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotGroupAdmin
	}
	return nil
}

// groupFromDB builds a [ProjectGroup] from its row and counts.
func groupFromDB(row *repository.ProjectsGroup, members, admins, projects int64) ProjectGroup {
	return ProjectGroup{
		ID:            row.ID,
		Workspace:     row.Workspace,
		Name:          row.Name,
		Slug:          row.Slug,
		Description:   db.ToString(row.Description),
		LucideIcon:    db.ToString(row.LucideIcon),
		Private:       row.Private,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
		MembersCount:  members,
		AdminsCount:   admins,
		ProjectsCount: projects,
	}
}

// setRole sets the reader's role and whether they may manage the group.
func (g *ProjectGroup) setRole(role GroupRole, wsAdmin bool) {
	g.MyRole = role
	g.CanManage = wsAdmin || role == GroupRoleAdmin
}
