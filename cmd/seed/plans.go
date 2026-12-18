package main

import (
	"context"
	"fmt"

	"github.com/brianvoe/gofakeit/v7"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// seedFeatures are the plan features a seeded plan may include.
var seedFeatures = []plans.Feature{
	chats.PlanFeature, calendars.PlanFeature, documents.PlanFeature, documents.FeatureCoediting,
	documents.FeatureComments, documents.FeatureApprovals, documents.FeatureTemplates, documents.FeatureImports,
	documents.FeatureExports,
}

// seedLimit is a plan limit on settings a seeded plan may set, with the
// range of its values.
type seedLimit struct {
	key      plans.LimitKey
	min, max int
}

// seedLimits are the plan limits on settings a seeded plan may set.
var seedLimits = []seedLimit{
	{chats.PlanLimitGroupMembers, 3, 50},
	{chats.PlanLimitMessageLength, 500, 16_000},
	{chats.PlanLimitMessageFiles, 0, 20},
	{chats.PlanLimitSyncMonths, 1, 24},
	{documents.PlanLimitVersions, 10, 1000},
	{documents.PlanLimitExportSize, 5, 100},
}

func (s *seeder) seedPlans(ctx context.Context, count int) error {
	repo := s.db.Write().GetRepository()
	s.logger.Info("seeding plans", zap.Int("count", count))

	for i := range count {
		params := randomPlanParams(fmt.Sprintf("%s-%s", gofakeit.AdjectiveDescriptive(), gofakeit.Word()))

		plan, err := repo.InsertPlan(ctx, params)
		if err != nil {
			return fmt.Errorf("failed to insert plan %d: %w", i, err)
		}
		if err = seedPlanContents(ctx, repo, plan.ID); err != nil {
			return fmt.Errorf("failed to seed the contents of plan %d: %w", i, err)
		}

		if (i+1)%500 == 0 {
			s.logger.Info("progress", zap.Int("seeded", i+1), zap.Int("total", count))
		}
	}

	s.logger.Info("plans seeded", zap.Int("count", count))
	return nil
}

// seedPlanContents gives a plan features (~70% each) and limits on
// settings (~50% each).
func seedPlanContents(ctx context.Context, repo repository.TXQuerier, plan types.IDV7) error {
	features := []string{}
	for _, f := range seedFeatures {
		if gofakeit.Float32Range(0, 1) < 0.7 {
			features = append(features, string(f))
		}
	}
	if err := repo.ReplacePlanFeatures(ctx, &repository.ReplacePlanFeaturesParams{
		Plan: plan, Features: features,
	}); err != nil {
		return err
	}
	for _, l := range seedLimits {
		if gofakeit.Float32Range(0, 1) >= 0.5 {
			continue
		}
		if err := repo.UpsertPlanLimit(ctx, &repository.UpsertPlanLimitParams{
			Plan: plan, Key: string(l.key), Value: int64(gofakeit.IntRange(l.min, l.max)),
		}); err != nil {
			return err
		}
	}
	return nil
}

// randomPlanParams draws the limits and description of a seeded plan.
func randomPlanParams(name string) *repository.InsertPlanParams {
	params := &repository.InsertPlanParams{
		Name: name,
	}

	// ~80% have a user limit
	if gofakeit.Float32Range(0, 1) < 0.8 {
		params.Users = db.FromInt4(int32(gofakeit.IntRange(5, 500)))
	}
	// ~70% have a storage limit (1MB–100GB)
	if gofakeit.Float32Range(0, 1) < 0.7 {
		params.Storage = db.FromInt8(int64(gofakeit.IntRange(1_000_000, 100_000_000_000)))
	}
	// ~60% have a message limit
	if gofakeit.Float32Range(0, 1) < 0.6 {
		params.Messages = db.FromInt8(int64(gofakeit.IntRange(100, 100_000)))
	}
	// ~75% have a project limit
	if gofakeit.Float32Range(0, 1) < 0.75 {
		params.Projects = db.FromInt4(int32(gofakeit.IntRange(1, 200)))
	}
	// ~65% have a document limit
	if gofakeit.Float32Range(0, 1) < 0.65 {
		params.Documents = db.FromInt4(int32(gofakeit.IntRange(10, 10_000)))
	}
	// ~70% have a call size limit (at least 2)
	if gofakeit.Float32Range(0, 1) < 0.7 {
		params.CallParticipants = db.FromInt4(int32(gofakeit.IntRange(2, 50)))
	}
	// ~50% have monthly call hours
	if gofakeit.Float32Range(0, 1) < 0.5 {
		params.CallHours = db.FromInt4(int32(gofakeit.IntRange(10, 1_000)))
	}
	// ~60% have a description
	if gofakeit.Float32Range(0, 1) < 0.6 {
		params.Description = db.FromString(gofakeit.Sentence(gofakeit.IntRange(6, 20)))
	}
	return params
}
