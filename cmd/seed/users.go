package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	dbPkg "busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//nolint:gocognit // it's a tool
func (s *seeder) seedUsers(ctx context.Context, count int) error {
	wsIDs, err := s.loadWorkspaceIDs(ctx)
	if err != nil {
		return err
	}
	if len(wsIDs) == 0 {
		return errors.New("no workspaces found; seed workspaces first (-t workspace)")
	}

	repo := s.db.Write().GetRepository()
	s.logger.Info("seeding users",
		zap.Int("count", count),
		zap.Int("workspaces", len(wsIDs)),
	)
	locales := slicesteroid.Map(i18n.All(), func(l i18n.Locale) repository.Locale {
		return l.Code()
	})

	for i := range count {
		// Use the seed-user mail domain prefix so the mail outbox skips
		// real SMTP delivery for these synthetic addresses
		// (`mailing.handleOutboxEmail`). Falling back to a real-looking
		// `gofakeit.DomainName()` would otherwise risk spamming third
		// parties whenever a seeded environment had outbound mail enabled.
		email := fmt.Sprintf(
			"seed-%d-%s@%s%s",
			i, gofakeit.LetterN(6),
			mailing.SeedUserEmailDomainPrefix,
			gofakeit.DomainName(),
		)
		params := &repository.InsertUserParams{
			Email:         strings.ToLower(email),
			InstanceAdmin: gofakeit.Float32Range(0, 1) < 0.05,  // ~5%
			Active:        gofakeit.Float32Range(0, 1) >= 0.05, // ~95% active
			Locale: repository.NullLocale{
				Valid:  true,
				Locale: locales[gofakeit.IntRange(0, len(locales)-1)],
			},
		}
		// ~60% have a password
		if gofakeit.Float32Range(0, 1) < 0.6 {
			hash, errHash := auth.CryptPassword(gofakeit.Password(true, true, true, true, false, 16))
			if errHash != nil {
				return fmt.Errorf("failed to hash password for user %d: %w", i, errHash)
			}
			params.Password = dbPkg.FromString(hash)
		}

		var usr *repository.User
		usr, err = repo.InsertUser(ctx, params)
		if err != nil {
			return fmt.Errorf("failed to insert user %d: %w", i, err)
		}

		// Pick 0..n random workspaces to join
		// ~20% in 0, ~40% in 1, ~25% in 2, ~15% in 3+
		memberCount := pickMembershipCount(len(wsIDs))
		memberOf := pickRandom(wsIDs, memberCount)

		for _, wsID := range memberOf {
			isWsAdmin := gofakeit.Float32Range(0, 1) < 0.1
			if _, err = repo.InsertUserWorkspace(ctx, &repository.InsertUserWorkspaceParams{
				User:      usr.ID,
				Workspace: wsID,
				Active:    true,
				IsAdmin:   isWsAdmin,
			}); err != nil {
				return fmt.Errorf("failed to add user %d to workspace: %w", i, err)
			}

			// Workspace-scoped first / last names are mandatory at the
			// domain layer (see workspaces.Instance.AddMember); always
			// seed them so the resulting fixture is consistent with what
			// the production AddMember path would produce. Other name
			// fields (title, middle name, nickname) remain probabilistic.
			wsNullID := types.NewNullIDV7FromIDV7(&wsID)
			if err = s.upsertWorkspaceNames(ctx, repo, usr.ID, wsNullID); err != nil {
				return fmt.Errorf("failed to upsert workspace names for user %d: %w", i, err)
			}
		}

		// Instance-level names (~80%)
		if gofakeit.Float32Range(0, 1) < 0.8 {
			if err = s.upsertNames(ctx, repo, usr.ID, types.NullIDV7{}); err != nil {
				return fmt.Errorf("failed to upsert instance names for user %d: %w", i, err)
			}
		}

		if (i+1)%500 == 0 {
			s.logger.Info("progress", zap.Int("seeded", i+1), zap.Int("total", count))
		}
	}

	s.logger.Info("users seeded", zap.Int("count", count))
	return nil
}

func (s *seeder) upsertNames(
	ctx context.Context,
	repo repository.TXQuerier,
	userID types.IDV7,
	workspace types.NullIDV7,
) error {
	params := &repository.UpsertUserNamesParams{
		User:      userID,
		Workspace: workspace,
	}

	if gofakeit.Float32Range(0, 1) < 0.2 {
		titles := []string{"Mr", "Mrs", "Ms", "Dr", "Prof"}
		params.Title = dbPkg.FromString(titles[gofakeit.IntRange(0, len(titles)-1)])
	}
	if gofakeit.Float32Range(0, 1) < 0.9 {
		params.FirstName = dbPkg.FromString(gofakeit.FirstName())
	}
	if gofakeit.Float32Range(0, 1) < 0.15 {
		params.MiddleName = dbPkg.FromString(gofakeit.LetterN(1) + ".")
	}
	if gofakeit.Float32Range(0, 1) < 0.85 {
		params.LastName = dbPkg.FromString(gofakeit.LastName())
	}
	if gofakeit.Float32Range(0, 1) < 0.25 {
		params.Nickname = dbPkg.FromString(gofakeit.Username())
	}

	_, err := repo.UpsertUserNames(ctx, params)
	return err
}

// upsertWorkspaceNames is the workspace-scoped variant used when seeding
// `users_workspaces` rows. The production `AddMember` path requires a
// first AND last name on every workspace membership, so the seeder
// guarantees both (no probability gating). Title / middle / nickname
// stay probabilistic to keep the fixture varied.
func (s *seeder) upsertWorkspaceNames(
	ctx context.Context,
	repo repository.TXQuerier,
	userID types.IDV7,
	workspace types.NullIDV7,
) error {
	params := &repository.UpsertUserNamesParams{
		User:      userID,
		Workspace: workspace,
		FirstName: dbPkg.FromString(gofakeit.FirstName()),
		LastName:  dbPkg.FromString(gofakeit.LastName()),
	}

	if gofakeit.Float32Range(0, 1) < 0.2 {
		titles := []string{"Mr", "Mrs", "Ms", "Dr", "Prof"}
		params.Title = dbPkg.FromString(titles[gofakeit.IntRange(0, len(titles)-1)])
	}
	if gofakeit.Float32Range(0, 1) < 0.15 {
		params.MiddleName = dbPkg.FromString(gofakeit.LetterN(1) + ".")
	}
	if gofakeit.Float32Range(0, 1) < 0.25 {
		params.Nickname = dbPkg.FromString(gofakeit.Username())
	}

	_, err := repo.UpsertUserNames(ctx, params)
	return err
}
