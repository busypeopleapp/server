package notifications

import (
	"encoding/json"
	"time"

	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// NotificationOutput is a notification.
type NotificationOutput struct {
	ID        types.IDV7      `json:"id"                validate:"required"`
	Kind      string          `json:"kind"              validate:"required" description:"What happened, as <domain>.<what> (document.mention...)"`
	Data      json.RawMessage `json:"data"                                  description:"What it concerns, as identifiers; resolve them through the API"`
	Actor     types.NullIDV7  `json:"actor,omitzero"                        description:"Who did it"`
	CreatedAt time.Time       `json:"created_at"`
	ReadAt    *time.Time      `json:"read_at,omitempty"`
}

// ListOutput is a page of notifications.
type ListOutput struct {
	List []NotificationOutput `json:"list" validate:"required"`
}

// UnreadCountOutput is how many notifications are unread.
type UnreadCountOutput struct {
	Unread int64 `json:"unread"`
}

// ReadOutput is how many notifications were marked read.
type ReadOutput struct {
	Read int64 `json:"read"`
}

func getNotificationOutput(n module.Notification) NotificationOutput {
	return NotificationOutput{
		ID: n.ID, Kind: n.Kind, Data: n.Data, Actor: n.Actor, CreatedAt: n.CreatedAt, ReadAt: n.ReadAt,
	}
}

// EmailPrefsOutput is how the caller is told by email about their unread
// notifications.
type EmailPrefsOutput struct {
	Mode          string `json:"mode"            validate:"required" description:"daily (the default), batched or off"`
	DailyTime     string `json:"daily_time"      validate:"required" description:"When the daily email goes, as HH:MM in the caller's time zone (else the workspace's); 08:00 by default"`
	BatchedPerDay int    `json:"batched_per_day" validate:"required" description:"How many batched emails a day at most, spaced 24 h / this apart; 4 by default"`
}

func getEmailPrefsOutput(p module.EmailPrefs) EmailPrefsOutput {
	return EmailPrefsOutput{Mode: string(p.Mode), DailyTime: p.DailyTime, BatchedPerDay: p.BatchedPerDay}
}
