package main

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/brianvoe/gofakeit/v7"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/ranks"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

// seedProjects inserts `count` projects spread across all workspaces
// that have at least one active member. Each project receives 10–80% of
// its workspace's active members (floor: 1) and ~10% of those members
// are flagged admin (floor: 1).
//
// If no workspace has any member, the function errors out — seed users
// first via `-t users`. Workspaces with zero members are skipped (a
// project requires at least one member, so we can't satisfy the spec
// for empty workspaces).
func (s *seeder) seedProjects(ctx context.Context, count int) error {
	wsIDs, err := s.loadWorkspaceIDs(ctx)
	if err != nil {
		return err
	}
	if len(wsIDs) == 0 {
		return errors.New("no workspaces found; seed workspaces first (-t workspaces)")
	}

	// Pre-load member lists per workspace so we don't re-query for every
	// project. Workspaces with zero active members are filtered out — we
	// can't satisfy "at least one member" there.
	membersByWS := make(map[types.IDV7][]types.IDV7, len(wsIDs))
	nonEmpty := make([]types.IDV7, 0, len(wsIDs))
	for _, wsID := range wsIDs {
		members, errMembers := s.loadActiveWorkspaceMembers(ctx, wsID)
		if errMembers != nil {
			return errMembers
		}
		if len(members) == 0 {
			continue
		}
		membersByWS[wsID] = members
		nonEmpty = append(nonEmpty, wsID)
	}
	if len(nonEmpty) == 0 {
		return errors.New("no workspaces with active members; seed users first (-t users)")
	}

	repo := s.db.Write().GetRepository()
	s.logger.Info("seeding projects",
		zap.Int("count", count),
		zap.Int("eligible_workspaces", len(nonEmpty)),
		zap.Int("skipped_empty_workspaces", len(wsIDs)-len(nonEmpty)),
	)

	// Shuffle once then round-robin so every eligible workspace gets at
	// least floor(count/len(nonEmpty)) projects, with the remainder
	// distributed to the first workspaces in the shuffled order.
	gofakeit.ShuffleAnySlice(nonEmpty)

	for i := range count {
		wsID := nonEmpty[i%len(nonEmpty)]
		members := membersByWS[wsID]

		if err = seedProject(ctx, repo, i, wsID, members); err != nil {
			return err
		}

		if (i+1)%500 == 0 {
			s.logger.Info("progress", zap.Int("seeded", i+1), zap.Int("total", count))
		}
	}

	s.logger.Info("projects seeded", zap.Int("count", count))
	return nil
}

// seedProject creates the i-th project in a workspace, with its folder and
// some of the members.
func seedProject(
	ctx context.Context,
	repo repository.TXQuerier,
	i int,
	wsID types.IDV7,
	members []types.IDV7,
) error {
	nMembers, nAdmins := pickProjectMemberCounts(len(members))
	chosen := pickRandom(members, nMembers)

	// Globally-unique project name via the loop index suffix; the
	// (name, workspace) unique constraint is then trivially satisfied.
	name := fmt.Sprintf("%s %s %d", gofakeit.AdjectiveDescriptive(), gofakeit.Noun(), i)

	params, errParams := projectParams(ctx, repo, wsID, name)
	if errParams != nil {
		return errParams
	}
	proj, errInsert := repo.InsertProject(ctx, params)
	if errInsert != nil {
		return fmt.Errorf("failed to insert project %d: %w", i, errInsert)
	}
	if err := seedProjectFolder(ctx, repo, proj); err != nil {
		return fmt.Errorf("failed to create the folder of project %d: %w", i, err)
	}

	for j, userID := range chosen {
		isAdmin := j < nAdmins
		if _, errMember := repo.InsertUserProject(ctx, &repository.InsertUserProjectParams{
			User:    userID,
			Project: proj.ID,
			IsAdmin: isAdmin,
		}); errMember != nil {
			return fmt.Errorf("failed to add member to project %d: %w", i, errMember)
		}
	}
	return nil
}

// seedProjectFolder creates a project's folder in `/projects` (and
// `/projects` itself when missing), with its access, as the server does on
// ProjectCreated: the seed writes projects without the broker.
func seedProjectFolder(ctx context.Context, repo repository.TXQuerier, proj *repository.Project) error {
	root, err := repo.SelectProjectsFolder(ctx, proj.Workspace)
	if db.IsErrNotFound(err) {
		root, err = repo.InsertFolder(ctx, &repository.InsertFolderParams{
			Workspace:  proj.Workspace,
			Name:       "projects",
			Rank:       "V",
			Restricted: true,
			System: repository.NullDocumentsFolderSystem{
				DocumentsFolderSystem: repository.DocumentsFolderSystemProjects, Valid: true,
			},
		})
	}
	if err != nil {
		return err
	}
	parent := types.NewNullIDV7FromIDV7(&root.ID)
	siblings, err := repo.SelectSiblings(
		ctx,
		&repository.SelectSiblingsParams{Workspace: proj.Workspace, Folder: parent},
	)
	if err != nil {
		return err
	}
	last := ""
	if len(siblings) > 0 {
		last = siblings[len(siblings)-1].Rank
	}
	rank, err := ranks.After(last)
	if err != nil {
		return err
	}
	folder, err := repo.InsertFolder(ctx, &repository.InsertFolderParams{
		Workspace:  proj.Workspace,
		Parent:     parent,
		Name:       proj.Name,
		Rank:       rank,
		Restricted: true,
		System: repository.NullDocumentsFolderSystem{
			DocumentsFolderSystem: repository.DocumentsFolderSystemProject, Valid: true,
		},
		Project: types.NewNullIDV7FromIDV7(&proj.ID),
	})
	if err != nil {
		return err
	}
	// Its members edit it, its admins manage it.
	for _, e := range []struct {
		principal repository.DocumentsPrincipal
		level     repository.DocumentsAccessLevel
	}{
		{repository.DocumentsPrincipalProjectMembers, repository.DocumentsAccessLevelEdit},
		{repository.DocumentsPrincipalProjectAdmins, repository.DocumentsAccessLevelManage},
	} {
		if err = repo.InsertAccessEntry(ctx, &repository.InsertAccessEntryParams{
			Workspace:        proj.Workspace,
			Folder:           types.NewNullIDV7FromIDV7(&folder.ID),
			Principal:        e.principal,
			PrincipalProject: types.NewNullIDV7FromIDV7(&proj.ID),
			Level:            e.level,
			Source:           repository.DocumentsAclSourceSystem,
		}); err != nil {
			return err
		}
	}
	return nil
}

// loadActiveWorkspaceMembers returns the active members of a workspace.
// Inactive memberships are excluded — they should not be picked as
// project members.
func (s *seeder) loadActiveWorkspaceMembers(ctx context.Context, wsID types.IDV7) ([]types.IDV7, error) {
	rows, err := s.db.Read().GetConn().Query(
		ctx,
		`SELECT "user" FROM users_workspaces WHERE workspace = $1 AND active IS TRUE`,
		wsID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query members of workspace %s: %w", wsID, err)
	}
	defer rows.Close()

	var ids []types.IDV7
	for rows.Next() {
		var id types.IDV7
		if err = rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan member id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// pickProjectMemberCounts returns the number of project members and the
// number of admins among them for a workspace with `wsMembers` active
// members. Members: 10–80% of the workspace, floor 1. Admins: 10% of
// members, floor 1, capped at the member count. Caller must ensure
// `wsMembers >= 1`.
func pickProjectMemberCounts(wsMembers int) (int, int) {
	percent := gofakeit.Float64Range(0.10, 0.80)
	nMembers := int(math.Ceil(float64(wsMembers) * percent))
	nMembers = max(1, min(nMembers, wsMembers))

	nAdmins := int(math.Round(float64(nMembers) * 0.10))
	nAdmins = max(1, min(nAdmins, nMembers))

	return nMembers, nAdmins
}

// projectParams builds a seeded project: a slug free in its workspace,
// like the app picks them; ~70% with a description, so the UI exercises
// both code paths; ~20% private; ~50% with milestones.
func projectParams(
	ctx context.Context, repo repository.Querier, workspace types.IDV7, name string,
) (*repository.InsertProjectParams, error) {
	slug, err := freeProjectSlug(ctx, repo, workspace, name)
	if err != nil {
		return nil, err
	}
	params := &repository.InsertProjectParams{
		Name:              name,
		Workspace:         workspace,
		Slug:              slug,
		Private:           gofakeit.Float32Range(0, 1) < 0.2,
		MilestonesEnabled: gofakeit.Float32Range(0, 1) < 0.5,
	}
	if gofakeit.Float32Range(0, 1) < 0.7 {
		params.Description = db.FromString(gofakeit.Sentence(gofakeit.IntRange(6, 20)))
	}
	return params, nil
}

// freeProjectSlug picks a project slug free in its workspace, like the app
// does.
func freeProjectSlug(ctx context.Context, repo repository.Querier, workspace types.IDV7, name string) (string, error) {
	base := slugs.Base(name, "project")
	taken, err := repo.SelectProjectSlugsLike(ctx,
		&repository.SelectProjectSlugsLikeParams{Workspace: workspace, Base: base})
	if err != nil {
		return "", fmt.Errorf("failed to list project slugs: %w", err)
	}
	return slugs.FirstFree(base, taken), nil
}
