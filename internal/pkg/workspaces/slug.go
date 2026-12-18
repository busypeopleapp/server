package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slugs"
)

// defaultSlug is the slug base of a workspace whose name yields no slug
// characters (e.g. only emoji).
const defaultSlug = "workspace"

// GenerateSlug generates a free slug for a given workspace name: the
// name's slug (see [slugs.Base]), or its first free "-N" variant. A
// reserved slug ([ReservedSlugs]) counts as taken: "Admin" gives "admin-2".
func (i *Instance) GenerateSlug(ctx context.Context, name string, tx ...pgx.Tx) (string, error) {
	base := slugs.Base(name, defaultSlug)
	taken, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectWorkspaceSlugsLike(ctx, base)
	if err != nil {
		i.logger.Warn("failed to list workspace slugs", zap.Error(err))
		return "", db.Error(err)
	}
	return slugs.FirstFree(base, append(taken, ReservedSlugs...)), nil
}

// CheckSlug tells whether a new workspace could take a slug: nil,
// [ErrInvalidSlug], [ErrReservedSlug] or [ErrUsedSlug] (a deleted workspace
// keeps its slug until its purge). Nothing holds a free one: Create can
// still return ErrUsedSlug later.
func (i *Instance) CheckSlug(ctx context.Context, slug string, tx ...pgx.Tx) error {
	if err := i.validateSlug(slug); err != nil {
		return err
	}
	taken, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectWorkspaceSlugTaken(ctx, slug)
	if err != nil {
		i.logger.Warn("failed to check a workspace slug", zap.Error(err))
		return db.Error(err)
	}
	if taken {
		return ErrUsedSlug
	}
	return nil
}
