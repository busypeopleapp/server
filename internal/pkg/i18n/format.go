package i18n

import "time"

// FormatDateIn formats `t` in the time zone `zone`, followed by the zone's
// name ("12/23/2026 9:19pm (Europe/Paris)"): for a text that is read
// where the reader's time zone is not known for sure.
func FormatDateIn(l Locale, t time.Time, layout string, zone *time.Location) string {
	return l.FormatDate(t.In(zone), layout) + " (" + zone.String() + ")"
}
