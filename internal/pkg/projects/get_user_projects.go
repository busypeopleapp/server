package projects

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// GetUserProjectsInWorkspace returns the projects in the given workspace
// the given user is a member of. The result is cached at
// `user_projects:<user>:<workspace>` for [projectCacheTTL] and invalidated
// from [Instance.toggleMember] on AddMember / RemoveMember. Project name
// edits and deletions invalidate `project:id:<id>` only, so this list may
// contain stale rows for at most [projectCacheTTL] after a project was
// updated or deleted.
func (i *Instance) GetUserProjectsInWorkspace(
	ctx context.Context,
	userID types.IDV7,
	workspace types.IDV7,
	tx ...pgx.Tx,
) ([]Project, error) {
	var rows []*repository.SelectUserProjectsInWorkspaceRow
	if err := i.cache.Once(
		ctx,
		getUserProjectsCacheKey(userID, workspace),
		&rows,
		projectCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
				SelectUserProjectsInWorkspace(ctx, &repository.SelectUserProjectsInWorkspaceParams{
					User:      userID,
					Workspace: workspace,
				})
		},
	); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get user projects in workspace")
		return nil, db.Error(err)
	}

	return slicesteroid.Map(rows, func(r *repository.SelectUserProjectsInWorkspaceRow) Project {
		return i.ProjectFromDB(r.Project, r.MemberCount, r.AdminCount, r.OpenedTasksCount)
	}), nil
}

func getUserProjectsCacheKey(user types.IDV7, workspace types.IDV7) string {
	return fmt.Sprintf("user_projects:%s:%s", user.String(), workspace.String())
}
