package projects

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// MaxFavoritesPerGroup is how many favorite projects a user may have in a
// project group, and among the projects of a workspace in no group.
const MaxFavoritesPerGroup = 5

// ErrFavoritesLimitReached is returned when adding a favorite to a group
// that already holds [MaxFavoritesPerGroup] of the user's.
var ErrFavoritesLimitReached = errors.New("too many favorite projects in the group")

// MyProject is a project as one of its members sees it in their list.
type MyProject struct {
	Project

	// Favorite tells the project is one of the user's favorites.
	Favorite bool
	// ActiveAt is when the project was last active: its latest activity,
	// else its last change.
	ActiveAt time.Time
}

// MyProjects returns the projects of a workspace the user is a member of:
// their favorites first, then the most recently active. The projects come
// from the cached list of [Instance.GetUserProjectsInWorkspace]; favorites
// and activity are read each time, so they are never stale.
func (i *Instance) MyProjects(ctx context.Context, user, workspace types.IDV7, tx ...pgx.Tx) ([]MyProject, error) {
	list, err := i.GetUserProjectsInWorkspace(ctx, user, workspace, tx...)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return []MyProject{}, nil
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectsFavoriteActivity(ctx, &repository.SelectProjectsFavoriteActivityParams{
			UserID: user, Ids: slicesteroid.Map(list, Project.ID),
		})
	if err != nil {
		i.logger.Warn("failed to read favorite projects and their activity", zap.Error(err))
		return nil, db.Error(err)
	}
	byID := make(map[types.IDV7]*repository.SelectProjectsFavoriteActivityRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	mine := slicesteroid.Map(list, func(p Project) MyProject {
		// A project deleted since the list was cached has no row.
		if r, ok := byID[p.ID()]; ok {
			return MyProject{Project: p, Favorite: r.Favorite, ActiveAt: r.ActiveAt}
		}
		return MyProject{Project: p, ActiveAt: p.UpdatedAt()}
	})
	slices.SortFunc(mine, compareMyProjects)
	return mine, nil
}

// AddFavorite adds a project to a user's favorites, and tells their own
// sockets. Adding a favorite again does nothing.
//
// Errors: [ErrNoSuchProject]; [ErrNotProjectMember] for anyone who is not a
// member of the project, workspace admins included; [ErrProjectArchived];
// [ErrFavoritesLimitReached] when the user already has
// [MaxFavoritesPerGroup] favorites in the project's group, or among the
// workspace's projects in no group.
func (i *Instance) AddFavorite(ctx context.Context, project, user types.IDV7, tx ...pgx.Tx) error {
	return i.changeFavorite(ctx, project, user, true, i.insertFavorite, tx...)
}

// RemoveFavorite removes a project from a user's favorites, and tells their
// own sockets. Removing a project that is not a favorite does nothing.
// Errors are those of [Instance.AddFavorite], but the limit.
func (i *Instance) RemoveFavorite(ctx context.Context, project, user types.IDV7, tx ...pgx.Tx) error {
	return i.changeFavorite(ctx, project, user, false, i.deleteFavorite, tx...)
}

// favoriteChange writes a change of a user's favorites; false when there
// was nothing to change.
type favoriteChange func(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
	locked *repository.LockProjectForFavoriteRow,
) (bool, error)

// changeFavorite checks the user may change the favorite, applies `change`
// and publishes it, in one transaction.
func (i *Instance) changeFavorite(
	ctx context.Context,
	project, user types.IDV7,
	favorite bool,
	change favoriteChange,
	tx ...pgx.Tx,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	locked, err := q.LockProjectForFavorite(ctx, project)
	if db.IsErrNotFound(err) {
		return ErrNoSuchProject
	}
	if err != nil {
		i.logger.Warn("failed to lock project for a favorite", zap.Error(err))
		return db.Error(err)
	}
	infos, err := i.membership(ctx, q, project, user)
	if err != nil {
		return err
	}
	if !infos.Member {
		return ErrNotProjectMember
	}
	if locked.ArchivedAt.Valid {
		return ErrProjectArchived
	}

	changed, err := change(ctx, q, project, user, locked)
	if err != nil || !changed {
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelProjects,
		&messages.ProjectsFavoritesChanged{
			WorkspaceID: locked.Workspace, UserID: user, ProjectID: project, Favorite: favorite,
		},
		broker.WithTX(tx[0]),
		broker.WithRoutingKey(locked.Workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish favorite projects change: %w", err)
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// insertFavorite is the [favoriteChange] of [Instance.AddFavorite].
func (i *Instance) insertFavorite(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
	locked *repository.LockProjectForFavoriteRow,
) (bool, error) {
	if err := q.LockUserProjectFavorites(ctx, user); err != nil {
		i.logger.Warn("failed to lock a user's favorite projects", zap.Error(err))
		return false, db.Error(err)
	}
	room, err := q.SelectProjectFavoriteRoom(ctx, &repository.SelectProjectFavoriteRoomParams{
		Project: project, UserID: user, Workspace: locked.Workspace, GroupID: locked.ProjectGroup,
	})
	if err != nil {
		i.logger.Warn("failed to count favorite projects", zap.Error(err))
		return false, db.Error(err)
	}
	if room.Favorite {
		return false, nil
	}
	if room.Others >= MaxFavoritesPerGroup {
		return false, ErrFavoritesLimitReached
	}
	added, err := q.InsertProjectFavorite(ctx, &repository.InsertProjectFavoriteParams{UserID: user, Project: project})
	if err != nil {
		i.logger.Warn("failed to add a favorite project", zap.Error(err))
		return false, db.Error(err)
	}
	return added > 0, nil
}

// deleteFavorite is the [favoriteChange] of [Instance.RemoveFavorite].
func (i *Instance) deleteFavorite(
	ctx context.Context,
	q repository.TXQuerier,
	project, user types.IDV7,
	_ *repository.LockProjectForFavoriteRow,
) (bool, error) {
	removed, err := q.DeleteProjectFavorite(
		ctx,
		&repository.DeleteProjectFavoriteParams{UserID: user, Project: project},
	)
	if err != nil {
		i.logger.Warn("failed to remove a favorite project", zap.Error(err))
		return false, db.Error(err)
	}
	return removed > 0, nil
}

// compareMyProjects orders favorites first, then the latest active, then by
// identifier.
func compareMyProjects(a, b MyProject) int {
	if a.Favorite != b.Favorite {
		if a.Favorite {
			return -1
		}
		return 1
	}
	return cmp.Or(b.ActiveAt.Compare(a.ActiveAt), strings.Compare(a.ID().String(), b.ID().String()))
}
