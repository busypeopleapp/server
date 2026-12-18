package exports

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
)

// Describe reads an export notification in the digest emails.
func Describe(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	_ string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	switch n.Kind {
	case NotificationReady:
		return notifications.EmailLine{Kind: mailing.ItemOther, Text: l.Get("Your data export is ready")}, true
	case NotificationFailed:
		return notifications.EmailLine{Kind: mailing.ItemOther, Text: l.Get("Your data export failed")}, true
	default:
		return notifications.EmailLine{}, false
	}
}

// registerDescribers tells notifications how the export kinds read in the
// digest emails.
func registerDescribers(i *Instance) {
	i.notifications.RegisterDescriber(NotificationReady, Describe)
	i.notifications.RegisterDescriber(NotificationFailed, Describe)
}
