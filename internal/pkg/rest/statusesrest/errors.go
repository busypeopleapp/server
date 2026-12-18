package statusesrest

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// Error maps the errors of the task statuses of the projects package to
// REST errors; other errors are returned as they are. A status of a
// project group reached through a project, or a status created in a
// project inheriting its group's, answers 403 TaskStatusManagedByGroup
// naming the group.
func Error(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	inherited, isInherited := errors.AsType[*projects.InheritedError](err)
	switch {
	case isInherited && errors.Is(err, projects.ErrTaskStatusManagedByGroup):
		return resterrors.New(resterrors.TaskStatusManagedByGroup).
			WithGroup(inherited.Group.ID.String(), inherited.Group.Name)
	case errors.Is(err, projects.ErrNoSuchTaskStatus):
		return resterrors.NewNotFound(loc.Get("task status does not exist"))
	case errors.Is(err, projects.ErrUsedStatusName):
		return resterrors.NewConflict(loc.Get("status name already used in this project"))
	case errors.Is(err, projects.ErrInvalidStatusName):
		return resterrors.NewInvalidRequest(loc.Get("invalid status name"))
	case errors.Is(err, projects.ErrUnreachableStatus):
		return resterrors.NewInvalidRequest(
			loc.Get("status is unreachable: must allow from_todo or list at least one after_status"),
		)
	case errors.Is(err, projects.ErrInvalidStatusReference):
		return resterrors.NewInvalidRequest(
			loc.Get("after_statuses contains an id that does not belong to this project"),
		)
	case errors.Is(err, projects.ErrTaskStatusInUse):
		return resterrors.NewConflict(loc.Get("status is still used by tasks; migrate them first"))
	case errors.Is(err, projects.ErrTaskStatusReferenced):
		return resterrors.NewConflict(
			loc.Get("status is referenced by another status's after_statuses; remove the references first"),
		)
	}
	return err
}
