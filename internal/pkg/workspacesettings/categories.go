package workspacesettings

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// CategoryInfo describes a category of workspace settings: the settings
// whose key starts with `Key.` (`chats.group.max_members` is in `chats`).
// Title and Description are registered with
// `i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "...")`
// (and `SETTING_CATEGORY_DESCRIPTION_CONTEXT`), so they are extracted for
// translation.
type CategoryInfo struct {
	Key         string
	Title       string
	Description string
}

var (
	categoryPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	categories      []CategoryInfo
)

// RegisterCategory declares categories of workspace settings, before the
// settings in them, typically from an `init()`.
func RegisterCategory(infos ...CategoryInfo) error {
	registryMtx.Lock()
	defer registryMtx.Unlock()
	for _, c := range infos {
		if !categoryPattern.MatchString(c.Key) || c.Title == "" || knownCategory(c.Key) {
			return fmt.Errorf("%w: category %q", ErrInvalidRegistration, c.Key)
		}
		categories = append(categories, c)
	}
	return nil
}

// Categories lists the registered categories, in registration order.
func Categories() []CategoryInfo {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	return slices.Clone(categories)
}

// CategoryOf is the category of a setting: the start of its key, up to its
// first dot.
func CategoryOf(key Key) string {
	category, _, _ := strings.Cut(string(key), ".")
	return category
}

// knownCategory tells whether a category is registered; the caller holds
// registryMtx.
func knownCategory(key string) bool {
	return slices.ContainsFunc(categories, func(c CategoryInfo) bool { return c.Key == key })
}
