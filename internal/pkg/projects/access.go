package projects

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/pkg/types"
)

// Access errors. A project, task, board or status the actor may not see is
// reported as missing ([ErrNoSuchProject], [ErrNoSuchTask], [ErrNoSuchBoard],
// [ErrNoSuchTaskStatus]), so its existence does not leak; a change refused
// on a project the actor sees is one of these.
var (
	// ErrNotProjectMember is returned when a change needs a project member
	// or a workspace admin.
	ErrNotProjectMember = errors.New("not a project member nor a workspace admin")
	// ErrNotProjectAdmin is returned when a change needs a project admin or
	// a workspace admin.
	ErrNotProjectAdmin = errors.New("not a project admin nor a workspace admin")
	// ErrProjectMemberInherited is returned when removing a member the
	// project's group gives: they leave by leaving the group.
	ErrProjectMemberInherited = errors.New("project member through the project's group")
	// ErrProjectAdminInherited is returned when revoking an admin right the
	// project's group gives: it is revoked in the group.
	ErrProjectAdminInherited = errors.New("project admin right given by the project's group")
)

// InheritedError is [ErrProjectMemberInherited],
// [ErrProjectAdminInherited] or [labels.ErrCategoryManagedByGroup] with
// the group the right, or the label category, comes from.
type InheritedError struct {
	Err   error
	Group GroupRef
}

// Error returns the message of the wrapped error.
func (e *InheritedError) Error() string {
	return e.Err.Error()
}

// Unwrap returns the wrapped error.
func (e *InheritedError) Unwrap() error {
	return e.Err
}

// Actor is who acts on a project: a user of its workspace.
//
// Unlike the calendars' or chats' actors, whether the user administers the
// workspace is asked only when a rule needs it (public projects, project
// members), through Workspace: the workspace itself, or [Admin] when the
// caller already knows. A nil Workspace means not a workspace admin.
type Actor struct {
	User      types.IDV7
	Workspace AdminChecker
}

// Admin is an [AdminChecker] with a known answer, whoever the user.
type Admin bool

// IsAdmin returns the known answer.
func (a Admin) IsAdmin(context.Context, types.IDV7, ...pgx.Tx) (bool, error) {
	return bool(a), nil
}

// RequireVisible checks the actor may read a project: anyone of its
// workspace for a public project; its members and the workspace admins for
// a private one, which is [ErrNoSuchProject] to anyone else.
func RequireVisible(ctx context.Context, project Project, actor Actor) error {
	if !project.Private() {
		return nil
	}
	ok, err := actor.workspaceAdmin(ctx)
	if err != nil || ok {
		return err
	}
	member, err := project.IsMember(ctx, actor.User)
	if err != nil {
		return fmt.Errorf("failed to check project membership: %w", err)
	}
	if !member {
		return ErrNoSuchProject
	}
	return nil
}

// RequireMember checks the actor is a member of the project (any role) or
// a workspace admin, archived or not ([ErrNotProjectMember]).
func RequireMember(ctx context.Context, project Project, actor Actor) error {
	ok, err := actor.workspaceAdmin(ctx)
	if err != nil || ok {
		return err
	}
	member, err := project.IsMember(ctx, actor.User)
	if err != nil {
		return fmt.Errorf("failed to check project membership: %w", err)
	}
	if !member {
		return ErrNotProjectMember
	}
	return nil
}

// RequireMemberToChange is [RequireMember] for a change, which an archived
// project refuses ([ErrProjectArchived]). Regular task work goes through it.
func RequireMemberToChange(ctx context.Context, project Project, actor Actor) error {
	if err := RequireMember(ctx, project, actor); err != nil {
		return err
	}
	return RequireNotArchived(project)
}

// RequireAdmin checks the actor is an admin of the project or of its
// workspace, archived or not ([ErrNotProjectAdmin]): archiving and
// unarchiving use it.
func RequireAdmin(ctx context.Context, project Project, actor Actor) error {
	ok, err := IsAdmin(ctx, project, actor)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotProjectAdmin
	}
	return nil
}

// RequireAdminToChange is [RequireAdmin] for a change, which an archived
// project refuses ([ErrProjectArchived]).
func RequireAdminToChange(ctx context.Context, project Project, actor Actor) error {
	if err := RequireAdmin(ctx, project, actor); err != nil {
		return err
	}
	return RequireNotArchived(project)
}

// IsAdmin reports whether the actor administers the project or its
// workspace: the rule of [RequireAdmin], as a boolean.
func IsAdmin(ctx context.Context, project Project, actor Actor) (bool, error) {
	ok, err := actor.workspaceAdmin(ctx)
	if err != nil || ok {
		return ok, err
	}
	admin, err := project.IsAdmin(ctx, actor.User)
	if err != nil {
		return false, fmt.Errorf("failed to check project admin: %w", err)
	}
	return admin, nil
}

// RequireNotArchived refuses changes to an archived project, which is
// read-only until unarchived ([ErrProjectArchived]).
func RequireNotArchived(project Project) error {
	if project.ArchivedAt() != nil {
		return ErrProjectArchived
	}
	return nil
}

// RequireBoardReadable checks the actor may read a board of a project it
// sees: a shared board or its own, or any board for the project members and
// the workspace admins. Someone else's personal board is [ErrNoSuchBoard].
func RequireBoardReadable(ctx context.Context, project Project, board Board, actor Actor) error {
	if board.Shared || (board.Owner.Valid && board.Owner.IDV7 == actor.User) {
		return nil
	}
	err := RequireMember(ctx, project, actor)
	if errors.Is(err, ErrNotProjectMember) {
		return ErrNoSuchBoard
	}
	return err
}

// ProjectInWorkspace returns a project of the workspace, or
// [ErrNoSuchProject]. It does not check the project is visible: see
// [Instance.VisibleProject].
func (i *Instance) ProjectInWorkspace(
	ctx context.Context,
	workspace, id types.IDV7,
	tx ...pgx.Tx,
) (Project, error) {
	p, err := i.Get(ctx, id, tx...)
	if err != nil {
		return nil, err
	}
	if p.Workspace() != workspace {
		return nil, ErrNoSuchProject
	}
	return p, nil
}

// VisibleProject returns a project of the workspace the actor may read
// ([RequireVisible]), or [ErrNoSuchProject].
func (i *Instance) VisibleProject(
	ctx context.Context,
	actor Actor,
	workspace, id types.IDV7,
	tx ...pgx.Tx,
) (Project, error) {
	p, err := i.ProjectInWorkspace(ctx, workspace, id, tx...)
	if err != nil {
		return nil, err
	}
	if err = RequireVisible(ctx, p, actor); err != nil {
		return nil, err
	}
	return p, nil
}

// TaskInProject returns a task of the project, or [ErrNoSuchTask].
func (i *Instance) TaskInProject(ctx context.Context, project, id types.IDV7, tx ...pgx.Tx) (Task, error) {
	t, err := i.GetTask(ctx, id, tx...)
	if err != nil {
		return Task{}, err
	}
	if t.Project != project {
		return Task{}, ErrNoSuchTask
	}
	return t, nil
}

// VisibleTask returns a task of the workspace, by id, with its project,
// when the actor may read the project; otherwise [ErrNoSuchTask].
func (i *Instance) VisibleTask(
	ctx context.Context,
	actor Actor,
	workspace, id types.IDV7,
	tx ...pgx.Tx,
) (Project, Task, error) {
	t, err := i.GetTask(ctx, id, tx...)
	if err != nil {
		return nil, Task{}, err
	}
	p, err := i.VisibleProject(ctx, actor, workspace, t.Project, tx...)
	if errors.Is(err, ErrNoSuchProject) {
		return nil, Task{}, ErrNoSuchTask
	}
	if err != nil {
		return nil, Task{}, err
	}
	return p, t, nil
}

// BoardInProject returns a board of the project, or [ErrNoSuchBoard]. It
// does not check the actor may read it: see [RequireBoardReadable].
func (i *Instance) BoardInProject(ctx context.Context, project, id types.IDV7, tx ...pgx.Tx) (Board, error) {
	b, err := i.GetBoard(ctx, id, tx...)
	if err != nil {
		return Board{}, err
	}
	if b.Project != project {
		return Board{}, ErrNoSuchBoard
	}
	return b, nil
}

// workspaceAdmin reports whether the actor administers the workspace.
func (a Actor) workspaceAdmin(ctx context.Context) (bool, error) {
	if a.Workspace == nil {
		return false, nil
	}
	ok, err := a.Workspace.IsAdmin(ctx, a.User)
	if err != nil {
		return false, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	return ok, nil
}
