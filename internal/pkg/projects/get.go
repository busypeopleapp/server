package projects

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchProject is returned when a requested project does not exist.
	ErrNoSuchProject = errors.New("no such project")
)

// Get retrieves a project by its identifier. The cached row carries
// the per-project member / admin counts read alongside it (see
// `SelectProjectByID`); the counts are point-in-time and refreshed
// only when the cache entry is invalidated (`Update`, `Delete`,
// `AddMember`, `RemoveMember`, `SetAdmin`, `UnsetAdmin`).
func (i *Instance) Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Project, error) {
	row := &repository.SelectProjectByIDRow{}
	if err := i.cache.Once(
		ctx,
		getProjectIDCacheKey(id),
		&row,
		projectCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
				SelectProjectByID(ctx, id)
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchProject
		}
		i.logger.Warn("failed to get project by id", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}

	return i.ProjectFromDB(row.Project, row.MemberCount, row.AdminCount, row.OpenedTasksCount), nil
}

func getProjectIDCacheKey(id types.IDV7) string {
	return fmt.Sprintf("project:id:%s", id.String())
}
