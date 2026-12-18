package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// EventProjectMoved is the live event of a project that moved to another
// group, or out of any: its data gives the groups, `from` and `to`, each
// null for none.
const EventProjectMoved = "project.moved"

// MoveParams are the parameters of [Instance.MoveToGroup].
type MoveParams struct {
	// Group is the group to move the project to; nil takes it out of its
	// group.
	Group *types.IDV7
	// Actor moves the project: an admin of the project, of its current
	// group if any and of the target group if any, or a workspace admin.
	Actor Actor
	// DryRun only checks and previews the move: nothing changes.
	DryRun bool
}

// MovePreview is what a move changes in the project's members. Members
// gained or lost join or leave the project, `IsAdmin` telling whether as
// admin; admins gained or lost stay members whose admin right changes.
type MovePreview struct {
	MembersGained []ProjectMember
	MembersLost   []ProjectMember
	AdminsGained  []ProjectMember
	AdminsLost    []ProjectMember
	// SelfLosesAccess tells the actor stops being a member of the project.
	SelfLosesAccess bool
	// SelfLosesAdmin tells the actor stops being an admin of the project.
	SelfLosesAdmin bool
	// Categories are the label categories of the group left that the
	// project's tasks or boards use: each goes to the target group's
	// category of the same name (Target set) or is copied into the
	// project (Target nil), with the tasks and boards using it.
	Categories []labels.CategoryMove
	// Conflicts stop the move; a real move with any is a
	// [*MoveConflictsError].
	Conflicts []labels.Conflict
	// Statuses is what the move does to the project's statuses: a copy
	// (it leaves its group for none while inheriting its statuses) or a
	// change of set (it joins a group); nil when they are left alone (it
	// leaves its group for none with statuses of its own).
	Statuses *StatusesChange
}

// ErrMoveConflicts is returned, as a [*MoveConflictsError], when the
// project's labels stop its move to the target group.
var ErrMoveConflicts = errors.New("the project's labels conflict with the target group's")

// MoveConflictsError is [ErrMoveConflicts] with every conflict.
type MoveConflictsError struct {
	Conflicts []labels.Conflict
}

// Error returns the message of [ErrMoveConflicts].
func (e *MoveConflictsError) Error() string {
	return ErrMoveConflicts.Error()
}

// Unwrap returns [ErrMoveConflicts].
func (e *MoveConflictsError) Unwrap() error {
	return ErrMoveConflicts
}

// MoveToGroup moves a project to another group, or out of any group,
// in one transaction: the project's own members stay, those its groups
// give change. Its labels follow (see [labels.Instance.PlanGroupMove]):
// each category of the group left that its tasks or boards use goes to
// the target group's category of the same name, or is copied into the
// project; tasks, board filters and `label` activities are rewritten to
// the match or the copy. It returns what the move changes in the members
// and the labels, and with `DryRun` only that. Moving a project to its
// own group changes nothing.
//
// Errors: [ErrNoSuchProject], [ErrNoSuchGroup] for a target group missing
// or of another workspace, [ErrNotProjectAdmin] or [ErrNotGroupAdmin]
// when the actor may not move it, [ErrProjectArchived], and a
// [*MoveConflictsError] listing every label conflict (a dry run returns
// them in the preview instead).
//
// The move publishes `ProjectUpdated`, the `project.moved` live event (to
// the project's audience after the move and the members it loses), and
// a [messages.ProjectsAccessChanged] to each member gained or lost; the
// members lost have their boards released as when leaving a project. It
// records a `project_group` activity and an admin log entry, and clears
// the caches of everyone whose rights changed after the commit.
func (i *Instance) MoveToGroup(
	ctx context.Context,
	project types.IDV7,
	params MoveParams,
	tx ...pgx.Tx,
) (*MovePreview, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	m, err := i.lockMove(ctx, q, project, params.Group)
	if err != nil {
		return nil, err
	}
	if err = i.requireMover(ctx, q, m, params.Actor, tx...); err != nil {
		return nil, err
	}
	if m.archived {
		return nil, ErrProjectArchived
	}
	if sameGroup(m.from, params.Group) {
		return &MovePreview{}, nil
	}
	before, err := i.rightsInGroup(ctx, q, project, m.from)
	if err != nil {
		return nil, err
	}
	after, err := i.rightsInGroup(ctx, q, project, params.Group)
	if err != nil {
		return nil, err
	}
	preview, err := i.movePreview(ctx, q, m.workspace, before, after, params.Actor.User)
	if err != nil {
		return nil, err
	}
	labelMove, err := i.planLabelMove(ctx, q, tx[0], project, m.from, params.Group)
	if err != nil {
		return nil, err
	}
	preview.Categories, preview.Conflicts = labelMove.plan.Categories, labelMove.plan.Conflicts
	if preview.Statuses, err = i.planMoveStatuses(ctx, q, m, params.Group); err != nil {
		return nil, err
	}
	if params.DryRun {
		return preview, nil
	}
	if len(preview.Conflicts) > 0 {
		return nil, &MoveConflictsError{Conflicts: preview.Conflicts}
	}

	if err = i.applyLabelMove(ctx, q, tx[0], labelMove); err != nil {
		return nil, err
	}
	if err = i.applyMoveStatuses(ctx, q, tx[0], m, preview.Statuses); err != nil {
		return nil, err
	}
	if err = q.SetProjectGroupOfProject(ctx, &repository.SetProjectGroupOfProjectParams{
		ID: project, GroupID: types.NewNullIDV7FromIDV7(params.Group),
	}); err != nil {
		i.logger.Warn("failed to move project to another group", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = i.publishMove(ctx, q, tx[0], m, params, preview); err != nil {
		return nil, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	i.clearGroupAccessCaches(ctx, &groupAccess{
		workspace: m.workspace,
		projects:  []types.IDV7{project},
		// Everyone's projects list names the project's group.
		users: allUsers(before, after),
	})
	return preview, nil
}

// move is what a move reads under its locks.
type move struct {
	project   types.IDV7
	workspace types.IDV7
	archived  bool
	// inherits tells the project uses its group's statuses.
	inherits bool
	from     *types.IDV7
	// groups are the source group, if any, then the target one, if any.
	groups []types.IDV7
	// names are the names of the source and target groups.
	names map[types.IDV7]string
}

// moveGroupRef names a group of a move in its activity, null for none.
type moveGroupRef struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name"`
}

// moveActivityDetails are the details of a move's activity: the groups
// left and joined, what became of the project's labels and of its
// statuses (null when left alone), and for a group's deletion the reason.
type moveActivityDetails struct {
	From     *moveGroupRef          `json:"from"`
	To       *moveGroupRef          `json:"to"`
	Labels   labelsMoveDetails      `json:"labels"`
	Statuses *statusesChangeDetails `json:"statuses"`
	Reason   string                 `json:"reason,omitempty"`
}

// labelsMoveDetails are the label categories of the group left the
// project's tasks or boards used: matched to the target's of the same
// name, or copied into the project, by name.
type labelsMoveDetails struct {
	Matched []string `json:"matched"`
	Copied  []string `json:"copied"`
}

// reasonGroupDeleted is the reason of the move out of a deleted group.
const reasonGroupDeleted = "group_deleted"

// labelsDetails are the labels part of a move's details.
func labelsDetails(categories []labels.CategoryMove) labelsMoveDetails {
	out := labelsMoveDetails{Matched: []string{}, Copied: []string{}}
	for _, c := range categories {
		if c.Target != nil {
			out.Matched = append(out.Matched, c.Category.Name)
		} else {
			out.Copied = append(out.Copied, c.Category.Name)
		}
	}
	return out
}

// movedData is the data of the `project.moved` live event.
type movedData struct {
	From *types.IDV7 `json:"from"`
	To   *types.IDV7 `json:"to"`
}

// lockMove locks the project, then its current group and the target one,
// and reads them.
func (i *Instance) lockMove(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	target *types.IDV7,
) (*move, error) {
	row, err := q.LockProjectForMove(ctx, project)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchProject
	}
	if err != nil {
		i.logger.Warn("failed to lock project for its move", zap.Error(err))
		return nil, db.Error(err)
	}
	m := &move{
		project:   row.ID,
		workspace: row.Workspace,
		archived:  row.ArchivedAt.Valid,
		inherits:  row.StatusesFromGroup,
		names:     map[types.IDV7]string{},
	}
	var ids []types.IDV7
	if row.ProjectGroup.Valid {
		m.from = new(row.ProjectGroup.IDV7)
		ids = append(ids, *m.from)
	}
	if target != nil && !slices.Contains(ids, *target) {
		ids = append(ids, *target)
	}
	if len(ids) == 0 {
		return m, nil
	}
	groups, err := q.LockProjectGroups(ctx, &repository.LockProjectGroupsParams{Ids: ids, Workspace: m.workspace})
	if err != nil {
		i.logger.Warn("failed to lock the groups of a move", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, g := range groups {
		m.names[g.ID] = g.Name
	}
	if target != nil {
		if _, ok := m.names[*target]; !ok {
			return nil, ErrNoSuchGroup
		}
	}
	m.groups = ids
	return m, nil
}

// requireMover checks the actor may move the project: a workspace admin,
// or an admin of the project ([ErrNotProjectAdmin]) and of its current
// group and the target one ([ErrNotGroupAdmin]).
func (i *Instance) requireMover(
	ctx context.Context,
	q repository.TXQuerier,
	m *move,
	actor Actor,
	tx ...pgx.Tx,
) error {
	wsAdmin, err := actor.workspaceAdmin(ctx)
	if err != nil || wsAdmin {
		return err
	}
	rights, err := i.membership(ctx, q, m.project, actor.User)
	if err != nil {
		return err
	}
	if !rights.Admin {
		return ErrNotProjectAdmin
	}
	for _, id := range m.groups {
		role, roleErr := i.GroupRole(ctx, id, actor.User, tx...)
		if roleErr != nil {
			return roleErr
		}
		if role != GroupRoleAdmin {
			return ErrNotGroupAdmin
		}
	}
	return nil
}

// rightsInGroup reads the members of the project, admin or not, when in
// `group` (nil for none).
func (i *Instance) rightsInGroup(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	group *types.IDV7,
) (map[types.IDV7]bool, error) {
	rows, err := q.SelectProjectRightsInGroup(ctx, &repository.SelectProjectRightsInGroupParams{
		Project: project, GroupID: types.NewNullIDV7FromIDV7(group),
	})
	if err != nil {
		i.logger.Warn("failed to read the rights of a project in a group", zap.Error(err))
		return nil, db.Error(err)
	}
	rights := make(map[types.IDV7]bool, len(rows))
	for _, r := range rows {
		rights[r.User] = r.IsAdmin
	}
	return rights, nil
}

// movePreview compares the members before and after a move, and names
// those whose rights change.
func (i *Instance) movePreview(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	before, after map[types.IDV7]bool,
	actor types.IDV7,
) (*MovePreview, error) {
	changed := changedUsers(before, after)
	preview := &MovePreview{}
	if len(changed) == 0 {
		return preview, nil
	}
	rows, err := q.SelectWorkspaceMembersAsProjectMembers(
		ctx,
		&repository.SelectWorkspaceMembersAsProjectMembersParams{Workspace: workspace, UserIds: changed},
	)
	if err != nil {
		i.logger.Warn("failed to read the members a move changes", zap.Error(err))
		return nil, db.Error(err)
	}
	members, _, err := i.membersFromRows(
		ctx,
		workspace,
		slicesteroid.Map(
			rows,
			func(r *repository.SelectWorkspaceMembersAsProjectMembersRow) *repository.SearchProjectMembersRow {
				return (*repository.SearchProjectMembersRow)(r)
			},
		),
	)
	if err != nil {
		return nil, err
	}
	for _, member := range members {
		wasAdmin, wasMember := before[member.UserID]
		isAdmin, isMember := after[member.UserID]
		switch {
		case isMember && !wasMember:
			member.IsAdmin = isAdmin
			preview.MembersGained = append(preview.MembersGained, member)
		case wasMember && !isMember:
			member.IsAdmin = wasAdmin
			preview.MembersLost = append(preview.MembersLost, member)
		case isAdmin && !wasAdmin:
			member.IsAdmin = true
			preview.AdminsGained = append(preview.AdminsGained, member)
		case wasAdmin && !isAdmin:
			preview.AdminsLost = append(preview.AdminsLost, member)
		}
	}
	wasAdmin, wasMember := before[actor]
	isAdmin, isMember := after[actor]
	preview.SelfLosesAccess = wasMember && !isMember
	preview.SelfLosesAdmin = wasAdmin && !isAdmin
	return preview, nil
}

// publishMove publishes and records a move, in its transaction.
func (i *Instance) publishMove(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	m *move,
	params MoveParams,
	preview *MovePreview,
) error {
	lost := slicesteroid.Map(preview.MembersLost, func(p ProjectMember) types.IDV7 { return p.UserID })
	for _, user := range lost {
		if err := i.releaseMemberBoards(ctx, q, m.project, user); err != nil {
			return err
		}
	}
	if err := i.publishProjectUpdatedMessage(ctx, tx, m.project, m.workspace); err != nil {
		return err
	}
	if err := i.live.Publish(ctx, tx, projectevents.Event{
		Project: m.project,
		Type:    EventProjectMoved,
		Data:    movedData{From: m.from, To: params.Group},
		Also:    lost,
	}); err != nil {
		return err
	}
	// The project's categories are its own and its new group's now.
	if err := i.publishEvent(ctx, tx, m.project, EventLabelsChanged, eventData{}); err != nil {
		return err
	}
	for _, member := range preview.MembersGained {
		if err := i.publishAccessChanged(
			ctx,
			tx,
			m.workspace,
			member.UserID,
			[]types.IDV7{m.project},
			nil,
		); err != nil {
			return err
		}
	}
	for _, user := range lost {
		if err := i.publishAccessChanged(ctx, tx, m.workspace, user, nil, []types.IDV7{m.project}); err != nil {
			return err
		}
	}
	if err := i.recordMoveActivity(ctx, tx, m, params.Actor.User, params.Group, moveActivityDetails{
		Labels: labelsDetails(preview.Categories), Statuses: preview.Statuses.details(),
	}); err != nil {
		return err
	}
	return i.logProjectUpdated(ctx, tx, m.project, &params.Actor.User)
}

// recordMoveActivity records the `project_group` activity of a move to
// `target` (nil for none): its subject is the group joined, or the group
// left when the project joins none, and its details give both, by id and
// name, with what `details` adds (labels, statuses, reason).
func (i *Instance) recordMoveActivity(
	ctx context.Context,
	tx pgx.Tx,
	m *move,
	user types.IDV7,
	target *types.IDV7,
	details moveActivityDetails,
) error {
	ref := func(id *types.IDV7) *moveGroupRef {
		if id == nil {
			return nil
		}
		return &moveGroupRef{ID: *id, Name: m.names[*id]}
	}
	details.From, details.To = ref(m.from), ref(target)
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("failed to encode move activity: %w", err)
	}
	subject := target
	if subject == nil {
		subject = m.from
	}
	if _, err = i.RecordActivity(ctx, RecordActivityParams{
		User:      user,
		Project:   m.project,
		Subject:   repository.ProjectActivitySubjectProjectGroup,
		SubjectID: *subject,
		Action:    repository.ProjectActivityActionUpdate,
		Details:   new(string(encoded)),
	}, tx); err != nil {
		return fmt.Errorf("failed to record project move activity: %w", err)
	}
	return nil
}

// leaveDeletedGroup takes each project of a group being deleted out of
// it, before the group goes: every category of the group a project uses
// is copied into the project (with no target group, nothing can
// conflict), and a project using the group's statuses gets a copy of
// them. Each records a move activity out of the group, its reason
// `group_deleted`, when `actor` is set.
func (i *Instance) leaveDeletedGroup(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	group, workspace types.IDV7,
	projects []types.IDV7,
	actor *types.IDV7,
) error {
	groups, err := q.LockProjectGroups(ctx, &repository.LockProjectGroupsParams{
		Ids: []types.IDV7{group}, Workspace: workspace,
	})
	if err != nil {
		i.logger.Warn("failed to lock the project group being deleted", zap.Error(err))
		return db.Error(err)
	}
	names := map[types.IDV7]string{}
	for _, g := range groups {
		names[g.ID] = g.Name
	}
	inheriting, err := q.SelectGroupInheritingProjects(ctx, group)
	if err != nil {
		i.logger.Warn("failed to list the projects using a group's statuses", zap.Error(err))
		return db.Error(err)
	}
	for _, p := range projects {
		m := &move{
			project:   p,
			workspace: workspace,
			from:      &group,
			inherits:  slices.Contains(inheriting, p),
			names:     names,
		}
		if err = i.leaveDeletedGroupProject(ctx, q, tx, m, actor); err != nil {
			return err
		}
	}
	return nil
}

// leaveDeletedGroupProject is leaveDeletedGroup for one project.
func (i *Instance) leaveDeletedGroupProject(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	m *move,
	actor *types.IDV7,
) error {
	labelMove, err := i.planLabelMove(ctx, q, tx, m.project, m.from, nil)
	if err != nil {
		return err
	}
	if err = i.applyLabelMove(ctx, q, tx, labelMove); err != nil {
		return err
	}
	if err = i.publishEvent(ctx, tx, m.project, EventLabelsChanged, eventData{}); err != nil {
		return err
	}
	var statuses *StatusesChange
	if m.inherits {
		statuses = &StatusesChange{Kind: StatusesCopied}
		if err = i.copyStatuses(ctx, q, tx, m.project, *m.from); err != nil {
			return err
		}
		// Before the group goes: a project inheriting statuses needs one.
		if err = q.SetProjectStatusesFromGroup(ctx, &repository.SetProjectStatusesFromGroupParams{
			ID: m.project, Inherit: false,
		}); err != nil {
			i.logger.Warn("failed to stop a project using a deleted group's statuses", zap.Error(err))
			return db.Error(err)
		}
	}
	if actor == nil {
		return nil
	}
	return i.recordMoveActivity(ctx, tx, m, *actor, nil, moveActivityDetails{
		Labels:   labelsDetails(labelMove.plan.Categories),
		Statuses: statuses.details(),
		Reason:   reasonGroupDeleted,
	})
}

// planMoveStatuses previews what a move to `target` (nil for none) does
// to the project's statuses: joining a group changes their set; leaving
// for none copies its group's when it inherits them, else leaves them.
func (i *Instance) planMoveStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	m *move,
	target *types.IDV7,
) (*StatusesChange, error) {
	if target != nil {
		return i.planStatusesReplace(ctx, q, m.project)
	}
	if m.inherits {
		return &StatusesChange{Kind: StatusesCopied}, nil
	}
	return nil, nil //nolint:nilnil // Statuses left alone.
}

// applyMoveStatuses applies what a move does to the project's statuses.
func (i *Instance) applyMoveStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	m *move,
	change *StatusesChange,
) error {
	switch {
	case change == nil:
		return nil
	case change.Kind == StatusesCopied:
		return i.copyStatuses(ctx, q, tx, m.project, *m.from)
	default:
		return i.replaceStatuses(ctx, q, tx, m.project)
	}
}

// changedUsers returns, sorted, the users whose rights differ between
// `before` and `after`.
func changedUsers(before, after map[types.IDV7]bool) []types.IDV7 {
	var users []types.IDV7
	for user, admin := range before {
		if isAdmin, ok := after[user]; !ok || isAdmin != admin {
			users = append(users, user)
		}
	}
	for user := range after {
		if _, ok := before[user]; !ok {
			users = append(users, user)
		}
	}
	sortIDs(users)
	return users
}

// allUsers returns, sorted, the members before or after a move.
func allUsers(before, after map[types.IDV7]bool) []types.IDV7 {
	users := make([]types.IDV7, 0, len(before)+len(after))
	for user := range before {
		users = append(users, user)
	}
	for user := range after {
		if _, ok := before[user]; !ok {
			users = append(users, user)
		}
	}
	sortIDs(users)
	return users
}

// sortIDs sorts identifiers, for a stable order of queries and events.
func sortIDs(ids []types.IDV7) {
	slices.SortFunc(ids, func(a, b types.IDV7) int { return strings.Compare(a.String(), b.String()) })
}

// sameGroup reports whether two optional groups are the same.
func sameGroup(a, b *types.IDV7) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
