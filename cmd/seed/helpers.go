package main

import (
	"context"
	"fmt"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/gosimple/slug"

	"busypeople.tech/server/pkg/types"
)

func (s *seeder) loadWorkspaceIDs(ctx context.Context) ([]types.IDV7, error) {
	return s.loadIDs(ctx, "SELECT id FROM workspaces")
}

// loadIDs runs a query returning one column of identifiers.
func (s *seeder) loadIDs(ctx context.Context, query string) ([]types.IDV7, error) {
	rows, err := s.db.Read().GetConn().Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query %q: %w", query, err)
	}
	defer rows.Close()

	var ids []types.IDV7
	for rows.Next() {
		var id types.IDV7
		if err = rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan an id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func slugify(name string, idx int) string {
	s := slug.Make(name)
	if len(s) > 55 {
		s = s[:55]
	}
	return fmt.Sprintf("%s-%d", s, idx)
}

func pickMembershipCount(maxWorkspaces int) int {
	r := gofakeit.Float32Range(0, 1)
	switch {
	case r < 0.2:
		return 0
	case r < 0.6:
		return 1
	case r < 0.85:
		return min(2, maxWorkspaces)
	default:
		return min(gofakeit.IntRange(3, 5), maxWorkspaces)
	}
}

func pickRandom(ids []types.IDV7, n int) []types.IDV7 {
	if n >= len(ids) {
		cp := make([]types.IDV7, len(ids))
		copy(cp, ids)
		return cp
	}
	shuffled := make([]types.IDV7, len(ids))
	copy(shuffled, ids)
	gofakeit.ShuffleAnySlice(shuffled)
	return shuffled[:n]
}
