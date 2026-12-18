package notifications

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// ListInput pages the caller's notifications.
type ListInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Unread bool `description:"Only the unread ones" query:"unread"`
}

// UnreadCountInput counts the caller's unread notifications.
type UnreadCountInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// ReadInput marks the caller's notifications read.
type ReadInput struct {
	workspace.AuthenticatedWorkspaceUser

	IDs []types.IDV7 `description:"The notifications to mark read, up to 200; none for all of them" json:"ids,omitempty" validate:"max=200"`
}

// EmailPrefsInput reads the caller's email preferences.
type EmailPrefsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PutEmailPrefsInput changes the caller's email preferences.
type PutEmailPrefsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Mode          string `description:"daily, batched or off"                                               json:"mode"            validate:"required,oneof=daily batched off"`
	DailyTime     string `description:"When the daily email goes, as HH:MM in the caller's time zone"       json:"daily_time"      validate:"required"`
	BatchedPerDay int    `description:"How many batched emails a day at most, 1 to 24: they are spaced out" json:"batched_per_day" validate:"required,min=1,max=24"`
}
