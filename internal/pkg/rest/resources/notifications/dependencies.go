package notifications

import (
	"context"

	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// Notifications reads and marks members' notifications.
type Notifications interface {
	List(ctx context.Context, params module.ListParams) ([]module.Notification, int64, error)
	UnreadCount(ctx context.Context, workspace, user types.IDV7) (int64, error)
	MarkRead(ctx context.Context, workspace, user types.IDV7, ids []types.IDV7) (int64, error)
	GetEmailPrefs(ctx context.Context, workspace, user types.IDV7) (module.EmailPrefs, error)
	SetEmailPrefs(ctx context.Context, workspace, user types.IDV7, prefs module.EmailPrefs) (module.EmailPrefs, error)
}

// Mailing tells whether the instance sends emails: without them, email
// preferences are not offered.
type Mailing interface {
	Enabled(ctx context.Context) bool
}
