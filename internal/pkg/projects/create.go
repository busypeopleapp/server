package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxNameLength is the maximum length of a project name.
	MaxNameLength = 128
)

var (
	// ErrInvalidName is returned when the project name is empty or too long.
	ErrInvalidName = errors.New("invalid project name")
	// ErrUsedName is returned when a project name is already taken in the workspace.
	ErrUsedName = errors.New("project name already used in workspace")
	// ErrInvalidWorkspace is returned when the referenced workspace does not exist.
	ErrInvalidWorkspace = errors.New("invalid workspace")
	// ErrInvalidUser is returned when an initial project member or admin
	// is not an active member of the project's workspace (or the user
	// does not exist). The error wraps the offending user IDs.
	ErrInvalidUser = errors.New("invalid project user")
	// ErrNotWorkspaceAdmin is returned when creating a project outside any
	// group by someone who is not a workspace admin.
	ErrNotWorkspaceAdmin = errors.New("not a workspace admin")
)

// CreateParams represents the parameters to create a project.
type CreateParams struct {
	Name      string     // Project name (required, 1..MaxNameLength).
	Workspace types.IDV7 // Workspace owning the project (required).
	// Description is the optional project description. An empty string
	// stores the column as NULL — the domain layer doesn't distinguish
	// the two and flattens both to "" on read.
	Description string
	// LucideIcon is the optional lucide icon name to assign. An empty
	// string stores the column as NULL.
	LucideIcon string
	// Private flags the project as private — hidden from non-members.
	// Defaults to false: omitting it produces a public project that any
	// workspace member can read. Only those who may create the project
	// (see Creator) set it.
	Private bool
	// Group puts the project in a project group of its workspace, whose
	// members, admins and label categories it inherits; nil for none.
	Group *types.IDV7
	// Creator is who creates the project, checked: a workspace admin, or
	// for a project in a group an admin of that group. nil skips the
	// check (system callers).
	Creator *Actor
	// MilestonesEnabled turns milestones on for the new project. Defaults
	// to false.
	MilestonesEnabled bool
	// Sprints sets the sprint settings; when enabled, the start day, the
	// length and the begin date are required (see [SprintSettings]).
	Sprints SprintSettingsParams
	// Admins lists user IDs to add as project admins at creation time.
	// Each user must be an active member of the project's workspace.
	// Duplicates are de-duped.
	Admins []types.IDV7
	// Members lists user IDs to add as plain project members at creation
	// time. Each user must be an active member of the project's
	// workspace. A user that appears in both `Admins` and `Members` is
	// treated as admin (the stronger role wins).
	Members []types.IDV7
	// Actor is the acting admin recorded on the audit log entry.
	// nil records a system-initiated event. The REST layer typically sets this
	// from the authenticated context (`authctx.GetUserID(ctx)`).
	Actor *types.IDV7
	// Locale is the language of the default statuses' names, the
	// creator's; nil for [i18n.DefaultLocale].
	Locale i18n.Locale
}

// initialMember pairs a user ID with the role assigned at project
// creation. Slices of these are derived from CreateParams.Admins +
// .Members in deterministic order (admins first, then members not
// already promoted) so the insert / event emission order is stable
// and testable.
type initialMember struct {
	User    types.IDV7
	IsAdmin bool
}

// Create creates a new project, publishes a ProjectCreated broker
// message and records an admin log entry — all within a single transaction.
// If `params.Admins` or `params.Members` are non-empty the listed users
// are validated as active workspace members, inserted into
// `users_projects`, and per-user `ProjectAddedMember` events / audit
// log entries are emitted. The full operation is atomic: a single
// invalid user fails the create with `ErrInvalidUser` before the
// project row is inserted.
//
// With `Group`, the project is created in that group (locked against its
// deletion, [ErrNoSuchGroup] when missing or of another workspace): the
// group's members gain it, each with a [messages.ProjectsAccessChanged],
// and their caches are cleared after the commit. `Creator`, when set,
// must be a workspace admin, or an admin of `Group` ([ErrNotGroupAdmin]);
// outside any group, a workspace admin only ([ErrNotWorkspaceAdmin]).
//
// If the caller passes an existing tx, it is reused (the caller owns commit).
func (i *Instance) Create(
	ctx context.Context,
	params CreateParams,
	tx ...pgx.Tx,
) (Project, error) {
	if params.Name == "" || len(params.Name) > MaxNameLength {
		return nil, fmt.Errorf("%w: must be between 1 and %d characters", ErrInvalidName, MaxNameLength)
	}
	sprints := SprintSettings{Current: 1}.Merge(params.Sprints)
	if err := sprints.Validate(); err != nil {
		return nil, err
	}
	sprintDay, sprintLength, sprintBegin := sprintSettingsToDB(sprints)

	initial := buildInitialMembers(params.Admins, params.Members)

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if err = i.requireCreator(ctx, q, params, tx...); err != nil {
		return nil, err
	}

	if err = i.checkProjectsQuota(ctx, params.Workspace, tx...); err != nil {
		return nil, err
	}

	if err = i.validateInitialMembers(ctx, params.Workspace, initial, tx...); err != nil {
		return nil, err
	}

	slug, err := i.freeProjectSlug(ctx, q, params.Workspace, params.Name)
	if err != nil {
		return nil, err
	}

	res, err := q.InsertProject(ctx, &repository.InsertProjectParams{
		Name:              params.Name,
		Workspace:         params.Workspace,
		Description:       db.NullString(params.Description),
		LucideIcon:        db.NullString(params.LucideIcon),
		Private:           params.Private,
		Slug:              slug,
		MilestonesEnabled: params.MilestonesEnabled,
		SprintsEnabled:    sprints.Enabled,
		SprintStartDay:    sprintDay,
		SprintLengthDays:  sprintLength,
		SprintBeginDate:   sprintBegin,
		ProjectGroup:      types.NewNullIDV7FromIDV7(params.Group),
	})
	if uniqueErr := projectUniqueViolation(err); uniqueErr != nil {
		return nil, uniqueErr
	}
	if db.IsForeignKeyViolation(err) {
		return nil, ErrInvalidWorkspace
	}
	if err != nil {
		i.logger.Warn("failed to create project", zap.Error(err))
		return nil, db.Error(err)
	}

	if err = i.publishProjectCreated(ctx, tx[0], res.ID, params.Workspace); err != nil {
		return nil, err
	}

	if err = i.logProjectCreated(ctx, tx[0], res.ID, params.Actor); err != nil {
		return nil, err
	}

	// A project created in a group inherits its statuses: none of its own.
	if params.Group == nil {
		if err = i.seedDefaultTaskStatuses(ctx, q, res.ID, params.Locale); err != nil {
			return nil, err
		}
	}

	if err = i.insertInitialMembers(ctx, q, tx[0], res.ID, initial, params.Actor); err != nil {
		return nil, err
	}

	rights, access, err := i.joinGroupAtCreation(ctx, q, tx[0], res.ID, params, initial)
	if err != nil {
		return nil, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	ProjectsCreatedTotal.Inc()
	i.clearGroupAccessCaches(ctx, access)

	// Counts at creation are the initial members, and those of its group.
	memberCount, adminCount := countRights(rights)
	// Brand-new project: no tasks have been created yet, so the
	// opened-tasks count is exactly zero.
	return i.ProjectFromDB(*res, memberCount, adminCount, 0), nil
}

// requireCreator locks the group the project is created in, if any, and
// checks the creator may create it there.
func (i *Instance) requireCreator(
	ctx context.Context,
	q repository.TXQuerier,
	params CreateParams,
	tx ...pgx.Tx,
) error {
	if params.Group != nil {
		groups, err := q.LockProjectGroups(ctx, &repository.LockProjectGroupsParams{
			Ids: []types.IDV7{*params.Group}, Workspace: params.Workspace,
		})
		if err != nil {
			i.logger.Warn("failed to lock the group of a new project", zap.Error(err))
			return db.Error(err)
		}
		if len(groups) == 0 {
			return ErrNoSuchGroup
		}
	}
	if params.Creator == nil {
		return nil
	}
	wsAdmin, err := params.Creator.workspaceAdmin(ctx)
	if err != nil || wsAdmin {
		return err
	}
	if params.Group == nil {
		return ErrNotWorkspaceAdmin
	}
	role, err := i.GroupRole(ctx, *params.Group, params.Creator.User, tx...)
	if err != nil {
		return err
	}
	if role != GroupRoleAdmin {
		return ErrNotGroupAdmin
	}
	return nil
}

// joinGroupAtCreation tells the members of the group a new project is
// created in, if any, that they gain it (its initial members are told by
// their own messages). It returns everyone's rights in the project, and
// the caches to clear after the commit (nil outside any group).
func (i *Instance) joinGroupAtCreation(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project types.IDV7,
	params CreateParams,
	initial []initialMember,
) (map[types.IDV7]bool, *groupAccess, error) {
	if params.Group == nil {
		rights := make(map[types.IDV7]bool, len(initial))
		for _, m := range initial {
			rights[m.User] = m.IsAdmin
		}
		return rights, nil, nil
	}
	rights, err := i.rightsInGroup(ctx, q, project, params.Group)
	if err != nil {
		return nil, nil, err
	}
	direct := make(map[types.IDV7]bool, len(initial))
	for _, m := range initial {
		direct[m.User] = true
	}
	users := make([]types.IDV7, 0, len(rights))
	for user := range rights {
		users = append(users, user)
	}
	slices.SortFunc(users, func(a, b types.IDV7) int { return strings.Compare(a.String(), b.String()) })
	for _, user := range users {
		if direct[user] {
			continue
		}
		if err = i.publishAccessChanged(ctx, tx, params.Workspace, user, []types.IDV7{project}, nil); err != nil {
			return nil, nil, err
		}
	}
	return rights, &groupAccess{workspace: params.Workspace, projects: []types.IDV7{project}, users: users}, nil
}

// countRights counts the members and the admins among rights.
func countRights(rights map[types.IDV7]bool) (int64, int64) {
	var admins int64
	for _, admin := range rights {
		if admin {
			admins++
		}
	}
	return int64(len(rights)), admins
}

// seedDefaultTaskStatuses inserts the default status flow into a
// freshly-created project. NULL = "todo" so we don't seed a Todo
// status — only In progress (reachable from todo) and Done
// (reachable only from In progress). They are named in `l`, once and for
// all: a status has one name, which the project admins may change.
//
// Runs in the same transaction as InsertProject, so a failed seed
// rolls the project insert back too. Insertion order matters for the
// "Done" → "after_statuses=[in_progress.id]" wiring.
func (i *Instance) seedDefaultTaskStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	l i18n.Locale,
) error {
	if l == nil {
		l = i18n.DefaultLocale
	}
	inProgressName := l.GetC("task status", "In progress")
	doneName := l.GetC("task status", "Done")
	inProgress, err := q.InsertTaskStatus(ctx, &repository.InsertTaskStatusParams{
		Project:       types.NewNullIDV7FromIDV7(&project),
		Name:          inProgressName,
		FromTodo:      true,
		AfterStatuses: []types.IDV7{},
	})
	if err != nil {
		i.logger.Warn(
			"failed to seed default task status",
			zap.String("project_id", project.String()),
			zap.String("name", inProgressName),
			zap.Error(err),
		)
		return fmt.Errorf("failed to seed default task status %q: %w", inProgressName, err)
	}

	if _, err = q.InsertTaskStatus(ctx, &repository.InsertTaskStatusParams{
		Project:       types.NewNullIDV7FromIDV7(&project),
		Name:          doneName,
		FromTodo:      false,
		AfterStatuses: []types.IDV7{inProgress.ID},
		Completes:     true,
	}); err != nil {
		i.logger.Warn(
			"failed to seed default task status",
			zap.String("project_id", project.String()),
			zap.String("name", doneName),
			zap.Error(err),
		)
		return fmt.Errorf("failed to seed default task status %q: %w", doneName, err)
	}
	return nil
}

// buildInitialMembers de-duplicates Admins + Members into a stable
// ordered list. Admins come first (in input order). Members not already
// promoted to admin follow (in input order). A user that appears in
// both lists keeps the admin role.
func buildInitialMembers(admins, members []types.IDV7) []initialMember {
	if len(admins) == 0 && len(members) == 0 {
		return nil
	}
	seen := make(map[types.IDV7]bool, len(admins)+len(members))
	out := make([]initialMember, 0, len(admins)+len(members))
	for _, u := range admins {
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, initialMember{User: u, IsAdmin: true})
	}
	for _, u := range members {
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, initialMember{User: u, IsAdmin: false})
	}
	return out
}

// validateInitialMembers verifies every user in `initial` is an active
// member of the workspace. Returns `ErrInvalidUser` wrapping the
// offending user IDs (sorted by their string form for stable error
// messages) when any are missing. Bulk validation is delegated to
// [workspaces.Handler.ActiveMembersIn] so the workspaces package
// remains the single owner of `users_workspaces` reads.
func (i *Instance) validateInitialMembers(
	ctx context.Context,
	workspace types.IDV7,
	initial []initialMember,
	tx ...pgx.Tx,
) error {
	if len(initial) == 0 {
		return nil
	}

	userIDs := make([]types.IDV7, 0, len(initial))
	for _, m := range initial {
		userIDs = append(userIDs, m.User)
	}

	present, err := i.workspaces.ActiveMembersIn(ctx, workspace, userIDs, tx...)
	if err != nil {
		return err
	}

	presentSet := make(map[types.IDV7]bool, len(present))
	for _, u := range present {
		presentSet[u] = true
	}

	var missing []string
	for _, m := range initial {
		if !presentSet[m.User] {
			missing = append(missing, m.User.String())
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("%w: %s", ErrInvalidUser, strings.Join(missing, ", "))
	}
	return nil
}

// insertInitialMembers inserts each `initial` member into users_projects
// and emits the matching outbox messages and admin-log entries. Every
// user produces a `ProjectAddedMember` event + a `project_members`
// audit-log entry; admins additionally produce a `ProjectGrantAdmin`
// event + a `project_admin` audit-log entry so consumers see the full
// role transition without joining `users_projects`.
//
// Runs inside the create tx so a single failure rolls everything back
// atomically. The per-user `project_member_infos:*` cache key cannot
// exist yet for a brand-new project, so no cache invalidation is
// needed here.
func (i *Instance) insertInitialMembers(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	project types.IDV7,
	initial []initialMember,
	actor *types.IDV7,
) error {
	for _, m := range initial {
		if _, err := q.InsertUserProject(ctx, &repository.InsertUserProjectParams{
			User:    m.User,
			Project: project,
			IsAdmin: m.IsAdmin,
		}); err != nil {
			i.logger.Warn(
				"failed to add initial project member",
				zap.String("project_id", project.String()),
				zap.String("user_id", m.User.String()),
				zap.Error(err),
			)
			return fmt.Errorf("failed to add initial project member: %w", err)
		}
		if err := i.publishProjectMember(ctx, tx, project, m.User, memberAdded); err != nil {
			return err
		}
		if err := i.recordMemberActivity(ctx, tx, project, m.User, true, actor); err != nil {
			return err
		}
		if !m.IsAdmin {
			continue
		}
		if err := i.publishProjectAdmin(ctx, tx, project, m.User, true); err != nil {
			return err
		}
		if err := i.recordAdminActivity(ctx, tx, project, m.User, true, actor); err != nil {
			return err
		}
	}
	return nil
}

func (i *Instance) publishProjectCreated(ctx context.Context, tx pgx.Tx, project, workspace types.IDV7) error {
	if _, err := i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewProjectCreated(project, workspace),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish project created message: %w", err)
	}
	return i.publishFreshEvent(ctx, tx, project, EventProjectCreated, eventData{})
}

func (i *Instance) logProjectCreated(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	admin *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      repository.AdminLogActionCreate,
		SubjectType: repository.AdminLogSubjectTypeProject,
		SubjectID:   id.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
