package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"go.uber.org/zap"

	"busypeople.tech/server/pkg/types"
)

// notificationsWindow is how far back seeded notifications go.
const notificationsWindow = 72 * time.Hour

// membership is a member of a workspace.
type membership struct {
	workspace, user types.IDV7
}

// seedNotifications creates `count` document mention notifications: for
// the user of `email` across all their workspaces when given, for random
// active members otherwise. Each one is by another member of the workspace,
// about one of its pages when it has some, created within the last three
// days, ~30% of them read.
func (s *seeder) seedNotifications(ctx context.Context, count int, email string) error {
	targets, err := s.notificationTargets(ctx, email)
	if err != nil {
		return err
	}
	s.logger.Info("seeding notifications", zap.Int("count", count), zap.Int("memberships", len(targets)))

	members := map[types.IDV7][]types.IDV7{}
	pages := map[types.IDV7][]types.IDV7{}
	now := time.Now()
	for i := range count {
		target := targets[gofakeit.IntRange(0, len(targets)-1)]
		if email != "" {
			target = targets[i%len(targets)]
		}
		actor, errActor := s.notificationActor(ctx, members, target)
		if errActor != nil {
			return errActor
		}
		document, errPage := s.notificationPage(ctx, pages, target.workspace)
		if errPage != nil {
			return errPage
		}
		data, _ := json.Marshal(map[string]any{
			"document": document.String(), "version": 1, "block": types.NewIDV7Random().String(),
		})
		created := now.Add(-randomSeconds(notificationsWindow))
		var read *time.Time
		if gofakeit.Float32Range(0, 1) < 0.3 {
			read = new(created.Add(randomSeconds(now.Sub(created))))
		}
		if _, err = s.db.Write().GetConn().Exec(ctx,
			`INSERT INTO notifications (workspace, "user", kind, data, actor, created_at, read_at)
			 VALUES ($1, $2, 'document.mention', $3, $4, $5, $6)`,
			target.workspace, target.user, data, actor, created, read,
		); err != nil {
			return fmt.Errorf("failed to insert notification %d: %w", i, err)
		}
		if (i+1)%500 == 0 {
			s.logger.Info("progress", zap.Int("seeded", i+1), zap.Int("total", count))
		}
	}
	s.logger.Info("notifications seeded", zap.Int("count", count))
	return nil
}

// notificationTargets are who to notify: the user of `email` in each of
// their workspaces, or every active membership.
func (s *seeder) notificationTargets(ctx context.Context, email string) ([]membership, error) {
	query := `SELECT workspace, "user" FROM users_workspaces WHERE active IS TRUE`
	var args []any
	if email != "" {
		query = `SELECT uw.workspace, uw."user" FROM users_workspaces uw JOIN users u ON u.id = uw."user"
			WHERE uw.active IS TRUE AND LOWER(u.email) = LOWER($1)`
		args = append(args, email)
	}
	rows, err := s.db.Read().GetConn().Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to read memberships: %w", err)
	}
	defer rows.Close()
	var out []membership
	for rows.Next() {
		var m membership
		if err = rows.Scan(&m.workspace, &m.user); err != nil {
			return nil, fmt.Errorf("failed to scan a membership: %w", err)
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read memberships: %w", err)
	}
	switch {
	case len(out) == 0 && email != "":
		return nil, fmt.Errorf("%s is no active member of any workspace", email)
	case len(out) == 0:
		return nil, errors.New("no active members; seed users first (-t users)")
	}
	return out, nil
}

// notificationActor is another active member of the target's workspace,
// nil when it has none.
func (s *seeder) notificationActor(
	ctx context.Context,
	cache map[types.IDV7][]types.IDV7,
	target membership,
) (types.NullIDV7, error) {
	members, ok := cache[target.workspace]
	if !ok {
		var err error
		if members, err = s.loadActiveWorkspaceMembers(ctx, target.workspace); err != nil {
			return types.NullIDV7{}, err
		}
		cache[target.workspace] = members
	}
	others := make([]types.IDV7, 0, len(members))
	for _, m := range members {
		if m != target.user {
			others = append(others, m)
		}
	}
	if len(others) == 0 {
		return types.NullIDV7{}, nil
	}
	actor := others[gofakeit.IntRange(0, len(others)-1)]
	return types.NewNullIDV7FromIDV7(&actor), nil
}

// notificationPage is a page of the workspace, a random id (a page since
// gone) when it has none.
func (s *seeder) notificationPage(
	ctx context.Context,
	cache map[types.IDV7][]types.IDV7,
	workspace types.IDV7,
) (types.IDV7, error) {
	pages, ok := cache[workspace]
	if !ok {
		rows, err := s.db.Read().GetConn().Query(ctx,
			`SELECT id FROM documents WHERE workspace = $1 AND profile = 'page' AND trashed_at IS NULL LIMIT 200`,
			workspace)
		if err != nil {
			return types.IDV7{}, fmt.Errorf("failed to read the pages of workspace %s: %w", workspace, err)
		}
		for rows.Next() {
			var id types.IDV7
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return types.IDV7{}, fmt.Errorf("failed to scan a page: %w", err)
			}
			pages = append(pages, id)
		}
		rows.Close()
		cache[workspace] = pages
	}
	if len(pages) == 0 {
		return types.NewIDV7Random(), nil
	}
	return pages[gofakeit.IntRange(0, len(pages)-1)], nil
}

// randomSeconds is a random duration from 0 to d, in whole seconds.
func randomSeconds(d time.Duration) time.Duration {
	return time.Duration(gofakeit.IntRange(0, int(d/time.Second))) * time.Second
}
