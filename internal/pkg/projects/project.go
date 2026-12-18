package projects

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Project is a project instance.
type Project interface {
	// AdminCount returns the number of users that are admins of the
	// project (subset of MemberCount).
	AdminCount() int64
	// ArchivedAt returns when the project was archived, nil when it is
	// not: an archived project is read-only.
	ArchivedAt() *time.Time
	// CreatedAt returns the date the project was created.
	CreatedAt() time.Time
	// Description returns the project description, or an empty string
	// when none is set. Empty string and SQL NULL are flattened — the
	// domain layer doesn't surface the difference.
	Description() string
	// GetMemberInfos gets a user membership information in project.
	// If the user is not a member, it returns nil.
	GetMemberInfos(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (*ProjectMemberInfos, error)
	// Group returns the project group the project is in, nil when it is
	// in none.
	Group() *types.IDV7
	// ID returns the ID of the project.
	ID() types.IDV7
	// IsAdmin checks if a user is a member of the project and admin.
	IsAdmin(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error)
	// IsMember checks if a user is a member of the project.
	IsMember(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error)
	// LucideIcon returns the lucide icon name assigned to the project,
	// or an empty string if none is set.
	LucideIcon() string
	// MemberCount returns the total number of users in this project
	// (admins included — admins are also members).
	MemberCount() int64
	// MilestonesEnabled reports whether the project uses milestones.
	// When off, milestones are hidden but kept.
	MilestonesEnabled() bool
	// Name returns the project name.
	Name() string
	// OpenedTasksCount returns the number of tasks (top-level + sub-tasks)
	// in this project that are neither archived nor completed — i.e.
	// active work. Snapshot at construction time, refreshed when the
	// project cache is invalidated by a task lifecycle event.
	OpenedTasksCount() int64
	// Private returns true when the project is private — only project
	// members (and workspace admins) may read it. Public projects
	// remain visible to every workspace user; write access is gated
	// by the membership/admin checks independently of this flag.
	Private() bool
	// Slug returns the project slug, unique among the projects of its
	// workspace.
	Slug() string
	// Sprints returns the sprint settings of the project (see
	// [SprintSettings]).
	Sprints() SprintSettings
	// StatusesFromGroup reports whether the project uses its group's
	// task statuses instead of its own (only ever true in a group).
	StatusesFromGroup() bool
	// UpdatedAt returns the date the project was last updated.
	UpdatedAt() time.Time
	// Workspace returns the workspace identifier owning the project.
	Workspace() types.IDV7
}

// ProjectInstance is the concrete implementation of the Project interface.
type ProjectInstance struct {
	adminCount       int64
	broker           Broker
	cache            cachestore.Storer
	data             repository.Project
	db               db.Handler
	instance         *Instance
	logger           *zap.Logger
	memberCount      int64
	openedTasksCount int64
}

// ProjectFromDB creates a Project instance from a repository.Project
// and the per-project counts read alongside it (members + admins +
// opened tasks). Callers without count information — typically
// Insert / Update paths that just persisted the row — can pass zeros;
// counts reflect the moment of read and are not refreshed in place,
// only on cache invalidation (see member/admin/task lifecycle ops).
func (i *Instance) ProjectFromDB(
	data repository.Project,
	memberCount, adminCount, openedTasksCount int64,
) Project {
	return &ProjectInstance{
		adminCount: adminCount,
		broker:     i.broker,
		cache:      i.cache,
		data:       data,
		db:         i.db,
		instance:   i,
		logger: i.logger.
			With(zap.String("project_id", data.ID.String())).
			With(zap.String("workspace_id", data.Workspace.String())),
		memberCount:      memberCount,
		openedTasksCount: openedTasksCount,
	}
}

// ID returns the identifier of the project.
func (p *ProjectInstance) ID() types.IDV7 {
	return p.data.ID
}

// Name returns the name of the project.
func (p *ProjectInstance) Name() string {
	return p.data.Name
}

// Sprints returns the sprint settings of the project.
func (p *ProjectInstance) Sprints() SprintSettings {
	return sprintSettingsFromDB(&p.data)
}

// MilestonesEnabled reports whether the project uses milestones.
func (p *ProjectInstance) MilestonesEnabled() bool {
	return p.data.MilestonesEnabled
}

// Slug returns the project slug, unique among the projects of its
// workspace.
func (p *ProjectInstance) Slug() string {
	return p.data.Slug
}

// StatusesFromGroup reports whether the project uses its group's task
// statuses.
func (p *ProjectInstance) StatusesFromGroup() bool {
	return p.data.StatusesFromGroup
}

// LucideIcon returns the lucide icon name assigned to the project, or an
// empty string if none is set.
func (p *ProjectInstance) LucideIcon() string {
	if p.data.LucideIcon.Valid {
		return p.data.LucideIcon.String
	}
	return ""
}

// Description returns the project description, or an empty string when
// the column is NULL. The domain layer flattens NULL and "" since
// callers don't need to distinguish.
func (p *ProjectInstance) Description() string {
	if p.data.Description.Valid {
		return p.data.Description.String
	}
	return ""
}

// Workspace returns the workspace identifier owning the project.
func (p *ProjectInstance) Workspace() types.IDV7 {
	return p.data.Workspace
}

// ArchivedAt returns when the project was archived, nil when it is not.
func (p *ProjectInstance) ArchivedAt() *time.Time {
	return db.ToTimePTR(p.data.ArchivedAt)
}

// CreatedAt returns the date the project was created.
func (p *ProjectInstance) CreatedAt() time.Time {
	return p.data.CreatedAt
}

// UpdatedAt returns the date the project was last updated.
func (p *ProjectInstance) UpdatedAt() time.Time {
	return p.data.UpdatedAt
}

// MemberCount returns the total number of users in this project
// (admins included). Snapshot at construction time — not refreshed
// in place after AddMember/RemoveMember; consumers reading recent
// values should `Get` the project again to pick up new counts.
func (p *ProjectInstance) MemberCount() int64 {
	return p.memberCount
}

// AdminCount returns the number of users that are admins of the
// project. Same staleness caveat as `MemberCount`.
func (p *ProjectInstance) AdminCount() int64 {
	return p.adminCount
}

// OpenedTasksCount returns the number of opened tasks in this
// project (neither archived nor completed). Same staleness caveat as
// `MemberCount`; refreshed when the cached project row is invalidated
// after a task lifecycle event.
func (p *ProjectInstance) OpenedTasksCount() int64 {
	return p.openedTasksCount
}

// Private returns true when the project is private — only project
// members (and workspace admins) may read it. Read directly off the
// cached `repository.Project` row; no per-call DB hit.
func (p *ProjectInstance) Private() bool {
	return p.data.Private
}

// Group returns the project group the project is in, nil when it is in
// none.
func (p *ProjectInstance) Group() *types.IDV7 {
	if !p.data.ProjectGroup.Valid {
		return nil
	}
	return new(p.data.ProjectGroup.IDV7)
}
