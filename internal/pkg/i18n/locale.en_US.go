package i18n

import (
	"busypeople.tech/server/internal/pkg/db/repository"
)

var (
	// DefaultLocale is the default locale.
	DefaultLocale Locale
)

func init() {
	loc, err := NewLocale(
		repository.LocaleEnUS,        // Code
		"English (United States)",    // Name
		"English (United States)",    // Localized Name
		"🇺🇸",                         // Flag
		2,                            // Forms
		"n!=1",                       // Plural Definition
		"1/2/06",                     // Short Date
		"01/02/2006 3:04pm",          // Short DateTime
		"January 2, 2006",            // Long Date
		"January 2, 2006 03:04:05pm", // Long DateTime
	)
	if err != nil {
		panic(err)
	}
	availableMtx.Lock()
	defer availableMtx.Unlock()
	if _, ok := availableLocales[repository.LocaleEnUS]; ok {
		return
	}
	availableLocales[repository.LocaleEnUS] = loc
	DefaultLocale = availableLocales[repository.LocaleEnUS]
	// do not remove this line, it's for generating test fixtures in po, does nothing, but do not remove it
	testExtractableStrings()
}
