package settings

import "strings"

// FullKey is the full key of a setting, `category.key`: how it is stored,
// and how the settings-changed broker message names it.
func FullKey(category, key Key) Key {
	return category + "." + key
}

// InCategory tells whether a full key (see [FullKey]) is a setting of
// `category`.
func InCategory(fullKey string, category Key) bool {
	return strings.HasPrefix(fullKey, string(category)+".")
}
