package settings

import (
	"context"
	"fmt"
)

// Public gets all public settings, grouped by category.
func (i *Instance) Public(ctx context.Context) (map[Key][]*Setting, error) {
	var results map[Key][]*Setting

	if err := i.store.Once(
		ctx,
		getPublicSettingCacheKey(),
		&results,
		settingsCacheTTL,
		func(ctx context.Context) (any, error) {
			all := i.InspectAll(ctx, false)
			res := make(map[Key][]*Setting)
			for catKey, settings := range all {
				for _, s := range settings {
					if s.Public {
						res[catKey] = append(res[catKey], s)
					}
				}
			}
			return res, nil
		},
	); err != nil {
		return nil, fmt.Errorf("failed to get public settings: %w", err)
	}
	return results, nil
}

func getPublicSettingCacheKey() string {
	return "settings:publics"
}
