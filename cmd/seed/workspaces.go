package main

import (
	"context"
	"fmt"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	dbPkg "busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func (s *seeder) seedWorkspaces(ctx context.Context, count int) error {
	repo := s.db.Write().GetRepository()
	planIDs, err := s.loadIDs(ctx, "SELECT id FROM plans")
	if err != nil {
		return err
	}
	userIDs, err := s.loadIDs(ctx, "SELECT id FROM users WHERE active IS TRUE")
	if err != nil {
		return err
	}
	s.logger.Info("seeding workspaces", zap.Int("count", count),
		zap.Int("plans", len(planIDs)), zap.Int("users", len(userIDs)))

	for i := range count {
		name := gofakeit.Company()
		if len(name) > 30 {
			name = name[:30]
		}
		wsSlug := slugify(name, i)
		desc := pgtype.Text{}
		if gofakeit.Float32Range(0, 1) < 0.7 {
			desc = dbPkg.FromString(gofakeit.Sentence(gofakeit.IntRange(5, 15)))
		}

		ws, errInsert := repo.InsertWorkspace(ctx, &repository.InsertWorkspaceParams{
			Name:        name,
			Slug:        wsSlug,
			Description: desc,
		})
		if errInsert != nil {
			return fmt.Errorf("failed to insert workspace %d: %w", i, errInsert)
		}
		if err = s.seedWorkspacePlan(ctx, repo, ws.ID, planIDs); err != nil {
			return fmt.Errorf("failed to assign a plan to workspace %d: %w", i, err)
		}
		if err = s.seedWorkspaceMembers(ctx, repo, ws.ID, userIDs); err != nil {
			return fmt.Errorf("failed to add members to workspace %d: %w", i, err)
		}

		if (i+1)%500 == 0 {
			s.logger.Info("progress", zap.Int("seeded", i+1), zap.Int("total", count))
		}
	}

	s.logger.Info("workspaces seeded", zap.Int("count", count))
	return nil
}

// seedWorkspacePlan assigns one of `plans` to ~75% of the workspaces.
func (s *seeder) seedWorkspacePlan(
	ctx context.Context,
	repo repository.TXQuerier,
	workspace types.IDV7,
	plans []types.IDV7,
) error {
	if len(plans) == 0 || gofakeit.Float32Range(0, 1) >= 0.75 {
		return nil
	}
	plan := plans[gofakeit.IntRange(0, len(plans)-1)]
	return repo.UpsertWorkspacePlan(ctx, &repository.UpsertWorkspacePlanParams{
		Workspace: workspace,
		Plan:      types.NewNullIDV7FromIDV7(&plan),
	})
}

// seedWorkspaceMembers adds 20 to 200 of the existing `users` to a
// workspace, with their workspace names; the first is its admin, and ~10%
// of the others are admins too.
func (s *seeder) seedWorkspaceMembers(
	ctx context.Context,
	repo repository.TXQuerier,
	workspace types.IDV7,
	users []types.IDV7,
) error {
	members := pickRandom(users, min(gofakeit.IntRange(20, 200), len(users)))
	wsNullID := types.NewNullIDV7FromIDV7(&workspace)
	for k, user := range members {
		if _, err := repo.InsertUserWorkspace(ctx, &repository.InsertUserWorkspaceParams{
			User:      user,
			Workspace: workspace,
			Active:    true,
			IsAdmin:   k == 0 || gofakeit.Float32Range(0, 1) < 0.1,
		}); err != nil {
			return err
		}
		if err := s.upsertWorkspaceNames(ctx, repo, user, wsNullID); err != nil {
			return err
		}
	}
	return nil
}
