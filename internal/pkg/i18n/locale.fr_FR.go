package i18n

import "busypeople.tech/server/internal/pkg/db/repository"

func init() {
	loc, err := NewLocale(
		repository.LocaleFrFR,     // Code
		"French (France)",         // Name
		"Français (France)",       // Localized Name
		"🇫🇷",                      // Flag
		2,                         // Forms
		"n>1",                     // Plural Definition
		"2/1/06",                  // Short Date
		"02/01/2006 15:04",        // Short DateTime
		"2 January 2006",          // Long Date
		"2 January 2006 15:04:05", // Long DateTime
	)
	if err != nil {
		panic(err)
	}
	availableMtx.Lock()
	defer availableMtx.Unlock()
	if _, ok := availableLocales[repository.LocaleFrFR]; ok {
		return
	}
	availableLocales[repository.LocaleFrFR] = loc
}
