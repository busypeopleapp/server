package projects

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidSlug is returned when a new project slug is not a valid
	// slug (see [slugs.Valid]).
	ErrInvalidSlug = errors.New("invalid project slug")
	// ErrUsedSlug is returned when a project slug is already used by
	// another project of the workspace.
	ErrUsedSlug = errors.New("project slug already used in workspace")
)

const (
	// defaultProjectSlug is the slug base of a project whose name yields
	// no slug characters (e.g. only emoji).
	defaultProjectSlug = "project"
	// projectNameUnique and projectSlugUnique are the unique constraints
	// of `projects`, told apart when an insert or update violates one.
	projectNameUnique = "projects_name_workspace_unique"
	projectSlugUnique = "projects_workspace_slug_unique"
)

// GetBySlug retrieves a project of `workspace` by its slug. Returns
// [ErrNoSuchProject] when no project of the workspace has it.
// Visibility (private projects) must be enforced by the caller, as with
// [Instance.Get].
func (i *Instance) GetBySlug(ctx context.Context, workspace types.IDV7, slug string, tx ...pgx.Tx) (Project, error) {
	id, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectIDBySlug(ctx, &repository.SelectProjectIDBySlugParams{Workspace: workspace, Slug: slug})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchProject
	}
	if err != nil {
		i.logger.Warn("failed to resolve project slug", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.Get(ctx, id, tx...)
}

// freeProjectSlug locks the workspace row (so concurrent creations and
// slug changes don't pick the same slug) and returns the slug of
// `name`, or its first free "-N" variant among the workspace's projects.
func (i *Instance) freeProjectSlug(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	name string,
) (string, error) {
	if err := i.lockWorkspaceProjects(ctx, q, workspace); err != nil {
		return "", err
	}
	base := slugs.Base(name, defaultProjectSlug)
	taken, err := q.SelectProjectSlugsLike(
		ctx,
		&repository.SelectProjectSlugsLikeParams{Workspace: workspace, Base: base},
	)
	if err != nil {
		i.logger.Warn("failed to list project slugs", zap.Error(err))
		return "", db.Error(err)
	}
	return slugs.FirstFree(base, taken), nil
}

// lockWorkspaceProjects locks the workspace row for the transaction;
// see [repository.Queries.LockWorkspaceProjects].
func (i *Instance) lockWorkspaceProjects(ctx context.Context, q repository.TXQuerier, workspace types.IDV7) error {
	if err := q.LockWorkspaceProjects(ctx, workspace); err != nil {
		i.logger.Warn("failed to lock workspace for project slugs", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// projectUniqueViolation maps a unique violation on `projects` to
// [ErrUsedSlug] or [ErrUsedName]; nil when `err` is not one.
func projectUniqueViolation(err error) error {
	switch {
	case db.IsUniqueViolationOn(err, projectSlugUnique):
		return ErrUsedSlug
	case db.IsUniqueViolationOn(err, projectNameUnique), db.IsUniqueViolation(err):
		return ErrUsedName
	}
	return nil
}
