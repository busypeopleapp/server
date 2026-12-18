package settings

import (
	"context"
	"slices"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
)

// Search returns a paginated list of settings grouped by category, optionally filtered by categories,
// text substring (matched against key, localized/english title, localized/english description),
// and modification status. Settings appear in registration order.
// The returned countByCategory map contains the total number of matching settings per category
// (before pagination).
func (i *Instance) Search(
	ctx context.Context,
	loc i18n.Locale,
	categories []Key,
	text string,
	onlyModified bool,
	offset, limit int32,
) (map[Key][]*Setting, int64, map[Key]int64, error) {
	all := i.InspectAll(ctx, onlyModified)

	categorySet := make(map[Key]struct{}, len(categories))
	for _, c := range categories {
		categorySet[c] = struct{}{}
	}

	lowerText := strings.ToLower(text)

	// Flatten all settings for pagination and count per category.
	type entry struct {
		catKey  Key
		setting *Setting
	}
	var flat []entry
	countByCategory := make(map[Key]int64)
	for catKey, settings := range all {
		if len(categorySet) > 0 {
			if _, ok := categorySet[catKey]; !ok {
				continue
			}
		}
		for _, s := range settings {
			if lowerText != "" && !matchesText(loc, s, lowerText) {
				continue
			}
			flat = append(flat, entry{catKey: catKey, setting: s})
			countByCategory[catKey]++
		}
	}

	total := int64(len(flat))

	// Sort by localized title for deterministic pagination.
	slices.SortFunc(flat, func(a, b entry) int {
		titleA := strings.ToLower(loc.GetC(SETTING_TITLE_CONTEXT, a.setting.Title))
		titleB := strings.ToLower(loc.GetC(SETTING_TITLE_CONTEXT, b.setting.Title))
		return strings.Compare(titleA, titleB)
	})

	// Apply pagination.
	start := min(int(offset), len(flat))
	end := min(start+int(limit), len(flat))
	page := flat[start:end]

	if len(page) == 0 {
		return nil, total, countByCategory, nil
	}

	// Group results by category.
	results := make(map[Key][]*Setting)
	for _, e := range page {
		results[e.catKey] = append(results[e.catKey], e.setting)
	}

	return results, total, countByCategory, nil
}

// matchesText checks if a setting matches the search text against key, title, or description
// (both localized and English).
func matchesText(loc i18n.Locale, s *Setting, lowerText string) bool {
	// Match against key.
	if strings.Contains(strings.ToLower(string(s.Key)), lowerText) {
		return true
	}

	// Match against English title (stored in RegisterParams).
	englishTitle := s.Title
	if strings.Contains(strings.ToLower(englishTitle), lowerText) {
		return true
	}

	// Match against English description.
	englishDesc := s.Description
	if englishDesc != "" && strings.Contains(strings.ToLower(englishDesc), lowerText) {
		return true
	}

	// Match against localized title.
	localizedTitle := loc.GetC(SETTING_TITLE_CONTEXT, englishTitle)
	if localizedTitle != englishTitle && strings.Contains(strings.ToLower(localizedTitle), lowerText) {
		return true
	}

	// Match against localized description.
	if englishDesc != "" {
		localizedDesc := loc.GetC(SETTING_DESCRIPTION_CONTEXT, englishDesc)
		if localizedDesc != englishDesc && strings.Contains(strings.ToLower(localizedDesc), lowerText) {
			return true
		}
	}

	return false
}
